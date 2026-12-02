//go:build integration

package http

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	drv "go.mongodb.org/mongo-driver/v2/mongo"

	apihttp "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/http"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/http/contract"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/http/handler"
	adaptermongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/adapter/mongo"
	authmongo "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/adapter/mongo"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/usecase"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/images"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/images/adapter/cloudinary"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/moderation"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/redis"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/platform/security"
)

// Spec 025, T007: foto de perfil y biografía de punta a punta, con MongoDB real
// (validadores estrictos), images.Service real contra un Cloudinary simulado y
// el router completo (cada respuesta se valida contra el contrato OpenAPI).

const (
	pfCloud  = "nube-de-prueba"
	pfKey    = "clave-publica-de-prueba"
	pfSecret = "secreto-de-prueba"
	pfBase   = "vaiven/test"
)

// avatarCloud simula la API de administración de Cloudinary: GET de un recurso.
type avatarCloud struct {
	mu        sync.Mutex
	resources map[string]bool // "type:publicId"
	down      bool
	lookups   int
	deleted   []string
}

// remove simula el borrado de la API de administración (spec 025, fase 2).
func (c *avatarCloud) remove(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("public_ids[]")
	c.mu.Lock()
	c.deleted = append(c.deleted, r.PathValue("type")+":"+id)
	delete(c.resources, r.PathValue("type")+":"+id)
	c.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"deleted": map[string]string{id: "deleted"}})
}

func (c *avatarCloud) put(typ, publicID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.resources[typ+":"+publicID] = true
}

func (c *avatarCloud) serve(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	c.lookups++
	ok, down := c.resources[r.PathValue("type")+":"+r.PathValue("id")], c.down
	c.mu.Unlock()
	if u, p, okAuth := r.BasicAuth(); !okAuth || u != pfKey || p != pfSecret {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	switch {
	case down:
		w.WriteHeader(http.StatusServiceUnavailable)
	case !ok:
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error":{"message":"Resource not found"}}`)
	default:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"public_id": r.PathValue("id"), "type": r.PathValue("type"), "format": "webp", "width": 400, "height": 400, "bytes": 2048,
		})
	}
}

// destroyed registra lo que el worker borra en Cloudinary.
type destroyed struct {
	mu  sync.Mutex
	ids []string
}

func (d *destroyed) Destroy(_ context.Context, r usecase.ImageRef) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ids = append(d.ids, r.Delivery+":"+r.PublicID)
	return nil
}

type profileIT struct {
	t     *testing.T
	db    *drv.Database
	api   *api
	svc   *usecase.Service
	cloud *avatarCloud
	gone  *destroyed
}

func newProfileIT(t *testing.T, opts ...func(*images.Config)) *profileIT {
	t.Helper()
	ctx := context.Background()
	db := flowClient.Database(fmt.Sprintf("profile_it_%d", time.Now().UnixNano()))
	t.Cleanup(func() { _ = db.Drop(context.Background()) })
	if _, err := adaptermongo.EnforceValidators(ctx, db, append(authmongo.ValidatorSpecs(), adaptermongo.OptionalFieldSpecs()...), true); err != nil {
		t.Fatal(err)
	}
	users, refresh, jobs := authmongo.NewUserRepo(db), authmongo.NewRefreshRepo(db), authmongo.NewDeletionJobs(db)
	if err := adaptermongo.EnsureAll(ctx, users, refresh, jobs); err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{authmongo.DeletionJobsCollection, "email_challenges"} {
		_ = db.CreateCollection(ctx, c)
	}

	cloud := &avatarCloud{resources: map[string]bool{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1_1/{cloud}/resources/image/{type}/{id...}", cloud.serve)
	mux.HandleFunc("DELETE /v1_1/{cloud}/resources/image/{type}", cloud.remove)
	cts := httptest.NewServer(mux)
	t.Cleanup(cts.Close)
	icfg := images.Config{
		CloudName: pfCloud, APIKey: pfKey, APISecret: pfSecret, BaseFolder: pfBase,
		AdminOptions: []cloudinary.AdminOption{cloudinary.WithAdminBaseURL(cts.URL)},
	}
	for _, o := range opts {
		o(&icfg)
	}
	imgs, err := images.New(icfg)
	if err != nil {
		t.Fatal(err)
	}
	jwt, err := security.NewJWT("clave-de-prueba-clave-de-prueba-0000", 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	hasher, err := security.NewHasher(0, 0)
	if err != nil {
		t.Fatal(err)
	}
	gone := &destroyed{}
	svc, err := usecase.NewService(usecase.Deps{
		Users: users, Refresh: refresh, Hasher: hasher, Access: jwt,
		NewRefresh: security.NewRefreshToken, HashRefresh: security.HashToken, RefreshTTL: 720 * time.Hour,
		Tx: adaptermongo.NewTxRunner(db), Jobs: jobs, Pending: users, Images: gone,
		Avatars: imgs, Moderation: moderation.NewFilter(), // como cmd/api
	})
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	limiter := redis.NewMemoryLimiter()
	mod, err := NewModule(ModuleDeps{Service: svc, Tokens: jwt, Log: log, Limiter: limiter, LimitPerMinute: 1000})
	if err != nil {
		t.Fatal(err)
	}
	router := apihttp.NewRouter(apihttp.Deps{
		Log: log, Pinger: flowClient, Meta: handler.MetaInfo{Name: "vaiven-backend"},
		Limiter: limiter, LimiterFallback: redis.NewMemoryLimiter(), Modules: []apihttp.Module{mod},
	})
	srv := httptest.NewServer(contract.Wrap(t, router, ""))
	t.Cleanup(srv.Close)
	return &profileIT{t: t, db: db, api: &api{t: t, srv: srv}, svc: svc, cloud: cloud, gone: gone}
}

func (e *profileIT) register(email string) person {
	e.t.Helper()
	var reg authBody
	body := fmt.Sprintf(`{"email":"%s","password":"%s","displayName":"Ana","acceptTerms":true,"isAdult":true}`, email, delPass)
	if st, code := e.api.call(http.MethodPost, "/api/v1/auth/register", body, "", &reg); st != http.StatusCreated {
		e.t.Fatalf("registro = %d %s", st, code)
	}
	return person{id: reg.User.ID, email: email, access: reg.Tokens.AccessToken}
}

// avatar sube (simulado) una foto de perfil de owner y devuelve su publicId.
func (e *profileIT) avatar(owner, name string) string {
	pid := pfBase + "/avatar/" + owner + "/" + name
	e.cloud.put("upload", pid)
	return pid
}

type meBody struct {
	Avatar *struct {
		PublicID string `json:"publicId"`
		URL      string `json:"url"`
		ThumbURL string `json:"thumbUrl"`
	} `json:"avatar"`
	Bio *string `json:"bio"`
}

func (e *profileIT) patch(p person, body string) (int, string, meBody) {
	e.t.Helper()
	var out meBody
	st, code := e.api.call(http.MethodPatch, "/api/v1/me", body, p.access, &out)
	return st, code, out
}

func (e *profileIT) jobs(userID string) []string {
	e.t.Helper()
	cur, err := e.db.Collection(authmongo.DeletionJobsCollection).Find(context.Background(), bson.D{{Key: "userId", Value: userID}})
	if err != nil {
		e.t.Fatal(err)
	}
	var docs []struct {
		Image struct {
			PublicID string `bson:"publicId"`
		} `bson:"payload"`
	}
	if err := cur.All(context.Background(), &docs); err != nil {
		e.t.Fatal(err)
	}
	out := make([]string, 0, len(docs))
	for _, d := range docs {
		out = append(out, d.Image.PublicID)
	}
	return out
}

func (e *profileIT) rawUser(id string) bson.M {
	e.t.Helper()
	oid, _ := bson.ObjectIDFromHex(id)
	var m bson.M
	if err := e.db.Collection(authmongo.UsersCollection).FindOne(context.Background(), bson.D{{Key: "_id", Value: oid}}).Decode(&m); err != nil {
		e.t.Fatal(err)
	}
	return m
}

func TestIntegrationProfileAvatarEndToEnd(t *testing.T) { // CA-02, CA-04, CA-05, CA-06
	ctx := context.Background()
	e := newProfileIT(t)
	ana := e.register("ana@example.com")

	a1 := e.avatar(ana.id, "a1")
	st, code, me := e.patch(ana, `{"avatar":{"publicId":"`+a1+`"},"bio":"Presto herramientas\nen Coyoacán"}`)
	if st != http.StatusOK || me.Avatar == nil || me.Avatar.PublicID != a1 || !strings.Contains(me.Avatar.URL, pfCloud) ||
		me.Avatar.ThumbURL == "" || me.Bio == nil || *me.Bio != "Presto herramientas\nen Coyoacán" {
		t.Fatalf("poner foto y bio = %d %s %+v", st, code, me)
	}
	var pub meBody
	if st, _ := e.api.call(http.MethodGet, "/api/v1/users/"+ana.id, "", ana.access, &pub); st != http.StatusOK || pub.Avatar == nil || pub.Bio == nil {
		t.Errorf("perfil público = %d %+v", st, pub)
	}
	if got := e.jobs(ana.id); len(got) != 0 {
		t.Errorf("la primera foto no encola borrados: %v", got)
	}

	// Misma foto: sin job.
	if st, _, _ := e.patch(ana, `{"avatar":{"publicId":"`+a1+`"}}`); st != http.StatusOK || len(e.jobs(ana.id)) != 0 {
		t.Errorf("misma foto = %d, jobs %v", st, e.jobs(ana.id))
	}

	// Reemplazar: job de la anterior y el worker la borra en Cloudinary.
	a2 := e.avatar(ana.id, "a2")
	if st, _, me := e.patch(ana, `{"avatar":{"publicId":"`+a2+`"}}`); st != http.StatusOK || me.Avatar.PublicID != a2 || me.Bio == nil {
		t.Fatalf("reemplazar = %d %+v", st, me)
	}
	if got := e.jobs(ana.id); len(got) != 1 || got[0] != a1 {
		t.Fatalf("jobs tras reemplazar = %v", got)
	}
	if _, err := e.svc.ResumeDeletions(ctx); err != nil {
		t.Fatal(err)
	}
	if len(e.gone.ids) != 1 || e.gone.ids[0] != "upload:"+a1 || len(e.jobs(ana.id)) != 0 {
		t.Errorf("borrado de la anterior = %v, jobs %v", e.gone.ids, e.jobs(ana.id))
	}

	// Quitar foto y bio: $unset y borrado de la foto.
	if st, _, me := e.patch(ana, `{"avatar":null,"bio":null}`); st != http.StatusOK || me.Avatar != nil || me.Bio != nil {
		t.Fatalf("quitar = %d %+v", st, me)
	}
	raw := e.rawUser(ana.id)
	if _, ok := raw["avatar"]; ok {
		t.Error("avatar debe quitarse con $unset")
	}
	if _, ok := raw["bio"]; ok {
		t.Error("bio debe quitarse con $unset")
	}
	if got := e.jobs(ana.id); len(got) != 1 || got[0] != a2 {
		t.Errorf("jobs tras quitar = %v", got)
	}

	// Validación: bio larga.
	if st, code, _ := e.patch(ana, `{"bio":"`+strings.Repeat("a", 161)+`"}`); st != http.StatusBadRequest || code != "validation_failed" {
		t.Errorf("bio larga = %d %s", st, code)
	}
}

func TestIntegrationProfileSecurity(t *testing.T) { // CA-03, CA-07, RNF-02
	e := newProfileIT(t)
	ana := e.register("ana@example.com")
	beto := e.register("beto@example.com")

	// IDOR: la foto de perfil de otra persona, aunque exista en Cloudinary.
	betoPhoto := e.avatar(beto.id, "b1")
	// Una foto propia pero subida para un objeto o como evidencia.
	itemPhoto := pfBase + "/item_photo/" + ana.id + "/x"
	e.cloud.put("upload", itemPhoto)
	evidence := pfBase + "/evidence/" + ana.id + "/x"
	e.cloud.put("authenticated", evidence)
	before := e.cloud.lookups
	for name, pid := range map[string]string{
		"foto de otra persona": betoPhoto, "foto de objeto": itemPhoto, "evidencia": evidence,
		"recorrido de ruta": pfBase + "/avatar/" + ana.id + "/../" + beto.id + "/b1",
		"otro entorno":      "vaiven/production/avatar/" + ana.id + "/x",
	} {
		st, code, _ := e.patch(ana, `{"avatar":{"publicId":"`+pid+`"},"bio":"no se guarda"}`)
		if st != http.StatusBadRequest || code != "validation_failed" {
			t.Errorf("%s = %d %s", name, st, code)
		}
	}
	if e.cloud.lookups != before {
		t.Errorf("una foto ajena se rechaza sin consultar a Cloudinary (%d consultas)", e.cloud.lookups-before)
	}
	if raw := e.rawUser(ana.id); raw["avatar"] != nil || raw["bio"] != nil {
		t.Errorf("nada debe cambiar: %v", raw)
	}

	// Foto propia que no se subió: 400; Cloudinary caído: 503 y nada cambia.
	if st, code, _ := e.patch(ana, `{"avatar":{"publicId":"`+pfBase+`/avatar/`+ana.id+`/nunca"}}`); st != http.StatusBadRequest || code != "validation_failed" {
		t.Errorf("foto inexistente = %d %s", st, code)
	}
	e.cloud.mu.Lock()
	e.cloud.down = true
	e.cloud.mu.Unlock()
	if st, code, _ := e.patch(ana, `{"avatar":{"publicId":"`+e.avatar(ana.id, "ok")+`"}}`); st != http.StatusServiceUnavailable || code != "service_unavailable" {
		t.Errorf("Cloudinary caído = %d %s", st, code)
	}

	// Sin sesión: 401.
	if st, code := e.api.call(http.MethodPatch, "/api/v1/me", `{"bio":"x"}`, "", nil); st != http.StatusUnauthorized || code != "unauthorized" {
		t.Errorf("sin sesión = %d %s", st, code)
	}
	// Mass assignment: correo, rol o estado no se editan.
	if st, _ := e.api.call(http.MethodPatch, "/api/v1/me", `{"bio":"Hola","role":"admin","email":"x@y.mx","status":"deactivated"}`, ana.access, nil); st == http.StatusOK {
		raw := e.rawUser(ana.id)
		if raw["role"] != "user" || raw["email"] != "ana@example.com" || raw["status"] != "active" {
			t.Errorf("asignación masiva: %v", raw)
		}
	}
}

func TestIntegrationProfileConcurrentReplace(t *testing.T) { // RNF-03
	e := newProfileIT(t)
	ana := e.register("ana@example.com")
	a0 := e.avatar(ana.id, "a0")
	if st, _, _ := e.patch(ana, `{"avatar":{"publicId":"`+a0+`"}}`); st != http.StatusOK {
		t.Fatal(st)
	}
	const n = 6
	ids := make([]string, n)
	for i := range ids {
		ids[i] = e.avatar(ana.id, fmt.Sprintf("c%d", i))
	}
	var wg sync.WaitGroup
	for _, pid := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = e.api.call(http.MethodPatch, "/api/v1/me", `{"avatar":{"publicId":"`+pid+`"}}`, ana.access, nil)
		}()
	}
	wg.Wait()
	// Cada foto que dejó de ser la actual tiene su job de borrado: n+1 fotos,
	// una vigente y n con job (ninguna huérfana).
	raw := e.rawUser(ana.id)
	b, _ := bson.Marshal(raw)
	var doc struct {
		Avatar struct {
			PublicID string `bson:"publicId"`
		} `bson:"avatar"`
	}
	_ = bson.Unmarshal(b, &doc)
	queued := map[string]bool{}
	for _, j := range e.jobs(ana.id) {
		if queued[j] {
			t.Errorf("foto encolada dos veces: %s", j)
		}
		queued[j] = true
	}
	if queued[doc.Avatar.PublicID] {
		t.Errorf("la foto vigente no debe borrarse: %s", doc.Avatar.PublicID)
	}
	for _, pid := range append(ids, a0) {
		if pid != doc.Avatar.PublicID && !queued[pid] {
			t.Errorf("foto huérfana sin job: %s", pid)
		}
	}
}

func TestIntegrationProfileDeleteAccount(t *testing.T) { // CA-08
	ctx := context.Background()
	e := newProfileIT(t)
	ana := e.register("ana@example.com")
	a1 := e.avatar(ana.id, "a1")
	if st, _, _ := e.patch(ana, `{"avatar":{"publicId":"`+a1+`"},"bio":"Hola","phone":"+525512345678"}`); st != http.StatusOK {
		t.Fatal(st)
	}
	if st, code := e.api.call(http.MethodDelete, "/api/v1/me", `{"password":"`+delPass+`"}`, ana.access, nil); st != http.StatusNoContent {
		t.Fatalf("baja = %d %s", st, code)
	}
	raw := e.rawUser(ana.id)
	for _, k := range []string{"avatar", "bio", "phone"} {
		if _, ok := raw[k]; ok {
			t.Errorf("tras la baja %s debe quitarse", k)
		}
	}
	if _, err := e.svc.ResumeDeletions(ctx); err != nil {
		t.Fatal(err)
	}
	if len(e.gone.ids) != 1 || e.gone.ids[0] != "upload:"+a1 {
		t.Errorf("la foto de perfil debe borrarse de Cloudinary: %v", e.gone.ids)
	}
	other := e.register("beto@example.com")
	var pub meBody
	if st, _ := e.api.call(http.MethodGet, "/api/v1/users/"+ana.id, "", other.access, &pub); st != http.StatusOK || pub.Avatar != nil || pub.Bio != nil {
		t.Errorf("perfil público tras la baja = %d %+v", st, pub)
	}
}
