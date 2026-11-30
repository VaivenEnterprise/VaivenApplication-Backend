//go:build integration

package mongo

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	tcmongo "github.com/testcontainers/testcontainers-go/modules/mongodb"
	"go.mongodb.org/mongo-driver/v2/bson"
	drv "go.mongodb.org/mongo-driver/v2/mongo"

	adaptermongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/mongo"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/audit"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/mongodb"
)

// Spec 020, Fase 2 (T010, T011): el Guard con MongoDB real. Las pruebas del
// repositorio (cadena, rol de solo insertar y leer, validador) están en
// repository_integration_test.go.

const (
	guardRoot = "root"
	guardPass = "rootpw"
	adminA    = "64ab0000000000000000000a"
)

// guardAdminURI devuelve la URI de un usuario root de un replica set con
// autenticación. AUDIT_TEST_MONGO_URI permite apuntar a uno ya levantado (solo
// para trabajo local donde Testcontainers no arranca); en la CI se usa
// Testcontainers.
func guardAdminURI(t *testing.T) string {
	t.Helper()
	if u := os.Getenv("AUDIT_TEST_MONGO_URI"); u != "" {
		return u
	}
	ctx := context.Background()
	c, err := tcmongo.Run(ctx, "mongo:7", tcmongo.WithReplicaSet("rs0"), tcmongo.WithUsername(guardRoot), tcmongo.WithPassword(guardPass))
	if err != nil {
		t.Fatalf("no se pudo iniciar MongoDB con Docker o Podman: %v", err)
	}
	t.Cleanup(func() { _ = c.Terminate(context.Background()) })
	uri, err := c.ConnectionString(ctx)
	if err != nil {
		t.Fatalf("ConnectionString: %v", err)
	}
	sep := "?"
	if strings.Contains(uri, "?") {
		sep = "&"
	}
	return uri + sep + "authSource=admin&directConnection=true"
}

func guardConnect(t *testing.T, uri string) *mongodb.Client {
	t.Helper()
	c, err := mongodb.Connect(context.Background(), uri, 30*time.Second)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = c.Disconnect(context.Background()) })
	return c
}

type guardEnv struct {
	admin  *drv.Database // root: prepara y manipula
	app    *drv.Database // usuario de la API: solo insert y find en audit_log
	reader *Reader
	guard  audit.Guard
}

// newGuardEnv aprovisiona audit_log como dbAdmin (Provision) y crea el rol y el
// usuario de la API como indica docs/servicios.md §11.
func newGuardEnv(t *testing.T) guardEnv {
	t.Helper()
	ctx := context.Background()
	rootURI := guardAdminURI(t)
	dbName := fmt.Sprintf("vaiven_audit_g_%d", time.Now().UnixNano())
	admin := guardConnect(t, rootURI).Database(dbName)
	t.Cleanup(func() { _ = admin.Drop(context.Background()) })
	if err := Provision(ctx, admin); err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if err := admin.CreateCollection(ctx, "actions"); err != nil { // existe antes de la transacción
		t.Fatalf("CreateCollection: %v", err)
	}
	role, user := "app_"+dbName, "u_"+dbName[len(dbName)-8:]
	privileges := bson.A{
		bson.D{{Key: "resource", Value: bson.D{{Key: "db", Value: dbName}, {Key: "collection", Value: Collection}}}, {Key: "actions", Value: bson.A{"insert", "find"}}},
		bson.D{{Key: "resource", Value: bson.D{{Key: "db", Value: dbName}, {Key: "collection", Value: "actions"}}}, {Key: "actions", Value: bson.A{"insert", "find", "update", "remove"}}},
	}
	if err := admin.RunCommand(ctx, bson.D{{Key: "createRole", Value: role}, {Key: "privileges", Value: privileges}, {Key: "roles", Value: bson.A{}}}).Err(); err != nil {
		t.Fatalf("createRole: %v", err)
	}
	if err := admin.RunCommand(ctx, bson.D{{Key: "createUser", Value: user}, {Key: "pwd", Value: "apppw"},
		{Key: "roles", Value: bson.A{bson.D{{Key: "role", Value: role}, {Key: "db", Value: dbName}}}}}).Err(); err != nil {
		t.Fatalf("createUser: %v", err)
	}
	u, err := url.Parse(rootURI)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(user, "apppw")
	q := u.Query()
	q.Set("authSource", dbName)
	u.RawQuery = q.Encode()
	app := guardConnect(t, u.String()).Database(dbName)
	return guardEnv{
		admin: admin, app: app, reader: NewReader(app),
		guard: audit.Guard{Rec: New(app), Tx: adaptermongo.NewTxRunner(app), RequestID: func(context.Context) string { return "req-1" }},
	}
}

func (e guardEnv) scan(t *testing.T, anchor string) (*audit.Break, audit.Result) {
	t.Helper()
	v, ok := audit.NewVerifier(anchor)
	if !ok {
		t.Fatal("ancla inválida")
	}
	if err := e.reader.Scan(context.Background(), func(r audit.Record) (bool, error) { return v.Add(r) != nil, nil }); err != nil {
		t.Fatalf("Scan: %v", err)
	}
	return v.Broken(), v.Result()
}

func targetOf(i int) string { return fmt.Sprintf("64ab00000000000000000%03d", i) }

// do ejecuta una «acción de administración» de ejemplo y su entrada en una transacción.
func (e guardEnv) do(ctx context.Context, i int, fail error) error {
	return e.guard.Do(ctx, adminA, audit.SanctionApply, func(tx context.Context) (string, error) {
		if _, err := e.app.Collection("actions").InsertOne(tx, bson.M{"n": i}); err != nil {
			return "", err
		}
		if fail != nil {
			return "", fail
		}
		return targetOf(i), nil
	})
}

func (e guardEnv) count(t *testing.T, col string) int64 {
	t.Helper()
	n, err := e.admin.Collection(col).CountDocuments(context.Background(), bson.D{})
	if err != nil {
		t.Fatalf("CountDocuments: %v", err)
	}
	return n
}

// CA-01, RF-05: la acción y su entrada entran juntas; si la acción se deshace no
// queda entrada; si la entrada falla no queda acción.
func TestIntegrationGuardSameTransaction(t *testing.T) {
	e := newGuardEnv(t)
	ctx := context.Background()
	if err := e.do(ctx, 1, nil); err != nil {
		t.Fatalf("acción: %v", err)
	}
	if e.count(t, "actions") != 1 || e.count(t, Collection) != 1 {
		t.Fatalf("acción=%d entradas=%d, want 1 y 1", e.count(t, "actions"), e.count(t, Collection))
	}
	if b, res := e.scan(t, ""); b != nil || res.Count != 1 {
		t.Fatalf("la cadena debe verificar: %v %+v", b, res)
	}

	boom := errors.New("la acción falla después de escribir")
	if err := e.do(ctx, 2, boom); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if e.count(t, "actions") != 1 || e.count(t, Collection) != 1 {
		t.Fatalf("rollback: acción=%d entradas=%d, want 1 y 1", e.count(t, "actions"), e.count(t, Collection))
	}

	// Una entrada inválida (actor con forma de correo) no se escribe y la acción
	// se deshace con 503: nunca hay acción sin entrada.
	err := e.guard.Do(ctx, "ana@example.com", audit.SanctionApply, func(tx context.Context) (string, error) {
		_, err := e.app.Collection("actions").InsertOne(tx, bson.M{"n": 3})
		return targetOf(3), err
	})
	if err == nil || !strings.Contains(err.Error(), "service_unavailable") {
		t.Fatalf("debe ser 503: %v", err)
	}
	if e.count(t, "actions") != 1 || e.count(t, Collection) != 1 {
		t.Fatalf("fallo cerrado: acción=%d entradas=%d, want 1 y 1", e.count(t, "actions"), e.count(t, Collection))
	}
}

// CA-05: veinte acciones simultáneas dejan una cadena sin huecos ni posiciones
// duplicadas.
func TestIntegrationGuardConcurrentActions(t *testing.T) {
	e := newGuardEnv(t)
	ctx := context.Background()
	const n = 20
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 1; i <= n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs <- e.do(ctx, i, nil)
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("una acción concurrente falló: %v", err)
		}
	}
	if b, res := e.scan(t, ""); b != nil || res.Count != n {
		t.Fatalf("cadena tras %d acciones simultáneas: %v %+v", n, b, res)
	}
	if e.count(t, "actions") != n || e.count(t, Collection) != n {
		t.Fatalf("acciones=%d entradas=%d, want %d", e.count(t, "actions"), e.count(t, Collection), n)
	}
}

// CA-02 a CA-04: la manipulación directa en la base la detecta la verificación.
func TestIntegrationVerifyDetectsTampering(t *testing.T) {
	ctx := context.Background()
	seed := func(t *testing.T) guardEnv {
		e := newGuardEnv(t)
		for i := 1; i <= 6; i++ {
			if err := e.do(ctx, i, nil); err != nil {
				t.Fatal(err)
			}
		}
		return e
	}
	col := func(e guardEnv) *drv.Collection { return e.admin.Collection(Collection) }
	idOf := func(t *testing.T, e guardEnv, seq int64) string {
		var d readDocument
		if err := col(e).FindOne(ctx, bson.D{{Key: "seq", Value: seq}}).Decode(&d); err != nil {
			t.Fatal(err)
		}
		return d.ID.Hex()
	}
	set := func(t *testing.T, e guardEnv, seq int64, field string, value any) {
		t.Helper()
		if _, err := col(e).UpdateOne(ctx, bson.D{{Key: "seq", Value: seq}}, bson.D{{Key: "$set", Value: bson.D{{Key: field, Value: value}}}}); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("registro modificado", func(t *testing.T) {
		e := seed(t)
		set(t, e, 3, "outcome", "denied")
		b, _ := e.scan(t, "")
		if b == nil || b.Kind != audit.BreakHash || b.Seq != 3 || b.ID != idOf(t, e, 3) {
			t.Fatalf("break = %+v", b)
		}
	})
	t.Run("registro eliminado del medio", func(t *testing.T) {
		e := seed(t)
		if _, err := col(e).DeleteOne(ctx, bson.D{{Key: "seq", Value: int64(3)}}); err != nil {
			t.Fatal(err)
		}
		if b, _ := e.scan(t, ""); b == nil || b.Kind != audit.BreakGap || b.Seq != 4 {
			t.Fatalf("break = %+v", b)
		}
	})
	t.Run("cadena cortada", func(t *testing.T) {
		e := seed(t)
		set(t, e, 5, "prevHash", strings.Repeat("b", 64))
		if b, _ := e.scan(t, ""); b == nil || b.Kind != audit.BreakPrevHash || b.Seq != 5 {
			t.Fatalf("break = %+v", b)
		}
	})
	t.Run("registro insertado a mano con hash falso", func(t *testing.T) {
		e := seed(t)
		var head readDocument
		if err := col(e).FindOne(ctx, bson.D{{Key: "seq", Value: int64(6)}}).Decode(&head); err != nil {
			t.Fatal(err)
		}
		now := time.Now().UTC().Truncate(time.Millisecond)
		if _, err := col(e).InsertOne(ctx, bson.M{
			"seq": int64(7), "actor": adminA, "action": string(audit.SanctionApply), "target": targetOf(9), "at": now,
			"requestId": "mano", "outcome": "success", "prevHash": head.Hash, "hash": strings.Repeat("a", 64),
			"createdAt": now, "updatedAt": now,
		}); err != nil {
			t.Fatal(err)
		}
		if b, _ := e.scan(t, ""); b == nil || b.Kind != audit.BreakHash || b.Seq != 7 {
			t.Fatalf("break = %+v", b)
		}
	})
	t.Run("documento mal formado (validador relajado por un administrador)", func(t *testing.T) {
		e := seed(t)
		if err := e.admin.RunCommand(ctx, bson.D{{Key: "collMod", Value: Collection}, {Key: "validator", Value: bson.D{}}}).Err(); err != nil {
			t.Fatal(err)
		}
		set(t, e, 2, "at", "ayer")
		if b, _ := e.scan(t, ""); b == nil || b.Kind != audit.BreakInvalid || b.Seq != 2 {
			t.Fatalf("break = %+v", b)
		}
	})
	t.Run("cola borrada, detectada con el hash anclado", func(t *testing.T) {
		e := seed(t)
		_, res := e.scan(t, "")
		anchor := res.Head
		if b, res := e.scan(t, anchor); b != nil || !res.AnchorFound {
			t.Fatalf("antes de borrar: %v %+v", b, res)
		}
		if _, err := col(e).DeleteMany(ctx, bson.D{{Key: "seq", Value: bson.D{{Key: "$gt", Value: int64(4)}}}}); err != nil {
			t.Fatal(err)
		}
		b, res := e.scan(t, anchor)
		if b != nil || res.Count != 4 || res.AnchorFound {
			t.Fatalf("break=%v res=%+v: la cadena restante es íntegra pero no contiene el ancla", b, res)
		}
	})
}

// RF-04 y spec 021: la baja de una cuenta no toca la bitácora, y las entradas
// solo llevan identificadores seudónimos (sin correos), así que la cadena sigue
// verificando.
func TestIntegrationAccountDeleteEntryKeepsChain(t *testing.T) {
	e := newGuardEnv(t)
	ctx := context.Background()
	user := "64ab0000000000000000000b"
	if err := e.do(ctx, 1, nil); err != nil {
		t.Fatal(err)
	}
	err := e.guard.Do(ctx, user, audit.AccountDelete, func(context.Context) (string, error) { return user, nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := e.do(ctx, 2, nil); err != nil {
		t.Fatal(err)
	}
	if b, res := e.scan(t, ""); b != nil || res.Count != 3 {
		t.Fatalf("%v %+v", b, res)
	}
	cur, err := e.admin.Collection(Collection).Find(ctx, bson.D{})
	if err != nil {
		t.Fatal(err)
	}
	var raws []bson.Raw
	if err := cur.All(ctx, &raws); err != nil {
		t.Fatal(err)
	}
	for _, r := range raws {
		if strings.Contains(r.String(), "@") {
			t.Errorf("la entrada no debe contener correos: %s", r)
		}
	}
}
