//go:build integration

package mongo

import (
	"context"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	drv "go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/usecase"
)

// rawPhone lee el teléfono tal como está guardado en MongoDB.
func rawPhone(t *testing.T, db *drv.Database, id string) (string, bool) {
	t.Helper()
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		t.Fatal(err)
	}
	var d bson.M
	if err := db.Collection(UsersCollection).FindOne(context.Background(), bson.D{{Key: "_id", Value: oid}}).Decode(&d); err != nil {
		t.Fatal(err)
	}
	v, ok := d["phone"]
	if !ok {
		return "", false
	}
	s, isString := v.(string)
	if !isString {
		t.Fatalf("phone no es string: %T", v)
	}
	return s, true
}

func TestIntegrationPhoneEncryptedAtRest(t *testing.T) {
	ctx := context.Background()
	db := newSchemaDB(t)
	repo := NewUserRepo(db)
	repo = repo.WithPIICipher(newPIITestRepo(t, piiTestKey, "", true).pii, true)
	const phone = "+5255000011"

	u := newUser("ana@example.com")
	u.Phone = ptr(phone)
	created, err := repo.Create(ctx, u)
	if err != nil || created.Phone == nil || *created.Phone != phone {
		t.Fatalf("Create = %+v, %v", created.Phone, err)
	}
	stored, ok := rawPhone(t, db, created.ID)
	if !ok || strings.Contains(stored, "5255000011") || !strings.HasPrefix(stored, "v1:") {
		t.Fatalf("el documento guarda el teléfono en claro: %q", stored)
	}
	got, err := repo.ByID(ctx, created.ID)
	if err != nil || got.Phone == nil || *got.Phone != phone {
		t.Fatalf("ByID = %v, %v", got.Phone, err)
	}

	// Actualizar el perfil vuelve a cifrar y devuelve el claro.
	upd, err := repo.UpdateProfile(ctx, created.ID, usecase.ProfileChanges{Phone: ptr("5255000022")}, time.Now())
	if err != nil || upd.Phone == nil || *upd.Phone != "5255000022" {
		t.Fatalf("UpdateProfile = %v, %v", upd.Phone, err)
	}
	if s, _ := rawPhone(t, db, created.ID); strings.Contains(s, "5255000022") {
		t.Fatalf("UpdateProfile guardó en claro: %q", s)
	}

	// Copiar el cifrado a otra cuenta no se puede leer.
	other := newUser("beto@example.com")
	other.Phone = ptr("5255000033")
	o, _ := repo.Create(ctx, other)
	s1, _ := rawPhone(t, db, created.ID)
	oid, _ := bson.ObjectIDFromHex(o.ID)
	if _, err := db.Collection(UsersCollection).UpdateOne(ctx, bson.D{{Key: "_id", Value: oid}}, bson.D{{Key: "$set", Value: bson.D{{Key: "phone", Value: s1}}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ByID(ctx, o.ID); err == nil {
		t.Fatal("leyó un teléfono copiado de otra cuenta")
	}

	// La baja sigue haciendo $unset: ni null ni texto cifrado.
	if err := repo.Deactivate(ctx, created.ID, "deleted-x@deleted.invalid", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, present := rawPhone(t, db, created.ID); present {
		t.Fatal("la baja no quitó el teléfono")
	}
}

func TestIntegrationReencryptPhones(t *testing.T) {
	ctx := context.Background()
	db := newSchemaDB(t)
	plainRepo := NewUserRepo(db) // sin cifrador: guarda en claro (datos heredados)
	var ids []string
	for i, email := range []string{"a@example.com", "b@example.com"} {
		u := newUser(email)
		u.Phone = ptr([]string{"5255000011", "5255000022"}[i])
		c, err := plainRepo.Create(ctx, u)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, c.ID)
	}
	if _, err := plainRepo.Create(ctx, newUser("c@example.com")); err != nil { // sin teléfono
		t.Fatal(err)
	}

	oldRepo := NewUserRepo(db).WithPIICipher(newPIITestRepo(t, piiTestKey, "", true).pii, true)
	dry, err := oldRepo.ReencryptPhones(ctx, false)
	if err != nil || dry.Scanned != 2 || dry.Plain != 2 || dry.Updated != 0 {
		t.Fatalf("dry-run = %+v, %v", dry, err)
	}
	if s, _ := rawPhone(t, db, ids[0]); s != "5255000011" {
		t.Fatalf("el dry-run escribió: %q", s)
	}
	for pass := 1; pass <= 2; pass++ {
		rep, err := oldRepo.ReencryptPhones(ctx, true)
		if err != nil {
			t.Fatal(err)
		}
		want := int64(2)
		if pass == 2 {
			want = 0 // idempotente
		}
		if rep.Updated != want {
			t.Fatalf("pasada %d: %+v", pass, rep)
		}
	}
	for _, id := range ids {
		if s, _ := rawPhone(t, db, id); !strings.HasPrefix(s, "v1:") || strings.Contains(s, "52550000") {
			t.Fatalf("sigue en claro: %q", s)
		}
	}

	// Rotación: la llave nueva re-cifra lo de la anterior y todo sigue legible.
	rot := NewUserRepo(db).WithPIICipher(newPIITestRepo(t, piiTestKey2, piiTestKey, true).pii, true)
	rep, err := rot.ReencryptPhones(ctx, true)
	if err != nil || rep.OldKey != 2 || rep.Updated != 2 || rep.Unreadable != 0 {
		t.Fatalf("rotación = %+v, %v", rep, err)
	}
	if rep, _ = rot.ReencryptPhones(ctx, true); rep.Updated != 0 || rep.Current != 2 {
		t.Fatalf("rotación no idempotente: %+v", rep)
	}
	u, err := rot.ByID(ctx, ids[1])
	if err != nil || u.Phone == nil || *u.Phone != "5255000022" {
		t.Fatalf("tras rotar: %v, %v", u.Phone, err)
	}
	// La llave vieja sola ya no lee.
	if _, err := oldRepo.ByID(ctx, ids[1]); err == nil {
		t.Fatal("la llave anterior no debería leer lo rotado")
	}
}
