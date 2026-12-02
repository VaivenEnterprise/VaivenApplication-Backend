package http

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
	images "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/images/domain"
)

// TestPatchMeAvatarAndBioParsing cubre ausente / null / valor (spec 025, RF-02,
// RF-04, RF-05) y la validación de entrada en la frontera (RNF-02).
func TestPatchMeAvatarAndBioParsing(t *testing.T) {
	hs := newHarness(t, 100)
	authz := hs.bearer(t, ana.ID, "user")
	pid := "vaiven/staging/avatar/" + ana.ID + "/abc"

	rec := hs.do(http.MethodPatch, "/api/v1/me", `{"avatar":{"publicId":"`+pid+`"},"bio":"Hola"}`, authz)
	c := hs.svc.gotChanges
	if rec.Code != http.StatusOK || c.Avatar == nil || c.Avatar.PublicID != pid || c.ClearAvatar || c.Bio == nil || *c.Bio != "Hola" || c.ClearBio {
		t.Fatalf("poner foto y bio = %d, %+v", rec.Code, c)
	}
	if c.AvatarImage != nil || c.Phone != nil || c.ClearPhone || hs.svc.gotUserID != ana.ID {
		t.Errorf("solo cambia lo enviado y para la persona del token: %+v", c)
	}

	rec = hs.do(http.MethodPatch, "/api/v1/me", `{"avatar":null,"bio":null}`, authz)
	if c := hs.svc.gotChanges; rec.Code != http.StatusOK || !c.ClearAvatar || !c.ClearBio || c.Avatar != nil || c.Bio != nil {
		t.Errorf("quitar = %d, %+v", rec.Code, c)
	}

	rec = hs.do(http.MethodPatch, "/api/v1/me", `{"displayName":"Ana"}`, authz)
	if c := hs.svc.gotChanges; rec.Code != http.StatusOK || c.Avatar != nil || c.ClearAvatar || c.Bio != nil || c.ClearBio {
		t.Errorf("ausentes no cambian: %+v", c)
	}

	bad := map[string]string{
		`{"avatar":"texto"}`:         "avatar",
		`{"avatar":{"publicId":""}}`: "avatar.publicId",
		`{"avatar":{}}`:              "avatar.publicId",
		`{"avatar":{"publicId":"` + strings.Repeat("a", 256) + `"}}`: "avatar.publicId",
		`{"avatar":{"publicId":"x","width":1}}`:                      "avatar",
		`{"avatar":[{"publicId":"x"}]}`:                              "avatar",
		`{"bio":12}`:                                                 "bio",
		`{"bio":"` + strings.Repeat("a", 641) + `"}`:                 "bio",
	}
	for body, field := range bad {
		hs.svc.gotChanges.Avatar = nil
		rec := hs.do(http.MethodPatch, "/api/v1/me", body, authz)
		code, fields := errOf(t, rec)
		if rec.Code != http.StatusBadRequest || code != "validation_failed" || len(fields) != 1 || fields[0] != field {
			t.Errorf("%s = %d %s %v", body[:min(len(body), 40)], rec.Code, code, fields)
		}
	}
}

// TestPatchMeProfileRequiresSession: sin token, 401 y el caso de uso no se llama
// (CA-07).
func TestPatchMeProfileRequiresSession(t *testing.T) {
	hs := newHarness(t, 100)
	for _, authz := range []string{"", "Bearer no-es-un-token"} {
		rec := hs.do(http.MethodPatch, "/api/v1/me", `{"avatar":{"publicId":"x"}}`, authz)
		if code, _ := errOf(t, rec); rec.Code != http.StatusUnauthorized || code != "unauthorized" || hs.svc.gotUserID != "" {
			t.Errorf("sin sesión (%q) = %d %s", authz, rec.Code, code)
		}
	}
}

// TestProfileResponses: avatar con url y thumbUrl y bio en /me y /users/{id};
// se omiten si no hay o tras la baja (RF-07).
func TestProfileResponses(t *testing.T) {
	hs := newHarness(t, 100)
	authz := hs.bearer(t, ana.ID, "user")
	bio := "Presto herramientas"
	u := ana
	u.Avatar = &images.Image{PublicID: "vaiven/staging/avatar/x/1", Width: 400, Height: 300, Format: "webp", Bytes: 1234, Delivery: images.DeliveryPublic}
	u.Bio = &bio
	hs.svc.user = &u

	type body struct {
		Avatar *struct {
			PublicID, Format, Delivery, URL, ThumbURL string
			Width, Height                             int
			Bytes                                     int64
		} `json:"avatar"`
		Bio   *string `json:"bio"`
		Email *string `json:"email"`
		Phone *string `json:"phone"`
	}
	read := func(rec interface{ Result() *http.Response }, path string) (body, map[string]json.RawMessage) {
		t.Helper()
		var b body
		var raw map[string]json.RawMessage
		res := rec.Result()
		defer res.Body.Close()
		dec := json.NewDecoder(res.Body)
		if err := dec.Decode(&raw); err != nil || res.StatusCode != http.StatusOK {
			t.Fatalf("%s = %d %v", path, res.StatusCode, err)
		}
		bs, _ := json.Marshal(raw)
		_ = json.Unmarshal(bs, &b)
		return b, raw
	}

	for _, path := range []string{"/api/v1/me", "/api/v1/users/" + ana.ID} {
		b, _ := read(hs.do(http.MethodGet, path, "", authz), path)
		if b.Avatar == nil || b.Avatar.URL != "https://res.example/"+u.Avatar.PublicID || b.Avatar.ThumbURL == "" ||
			b.Avatar.Width != 400 || b.Avatar.Delivery != "public" || b.Bio == nil || *b.Bio != bio {
			t.Errorf("%s: avatar/bio = %+v %v", path, b.Avatar, b.Bio)
		}
	}
	// El perfil público nunca lleva correo ni teléfono (Art. VI.4).
	if b, _ := read(hs.do(http.MethodGet, "/api/v1/users/"+ana.ID, "", authz), "public"); b.Email != nil || b.Phone != nil {
		t.Error("el perfil público expone datos privados")
	}

	// Sin URL calculable, la foto se omite (no se rompe la respuesta).
	u.Avatar.PublicID = "sin-url"
	if _, raw := read(hs.do(http.MethodGet, "/api/v1/me", "", authz), "sin-url"); raw["avatar"] != nil {
		t.Errorf("avatar sin URL debe omitirse: %s", raw["avatar"])
	}

	// Sin foto ni bio: los campos no aparecen (ni como null).
	u.Avatar, u.Bio = nil, nil
	for _, path := range []string{"/api/v1/me", "/api/v1/users/" + ana.ID} {
		if _, raw := read(hs.do(http.MethodGet, path, "", authz), path); raw["avatar"] != nil || raw["bio"] != nil {
			t.Errorf("%s: deben omitirse: %v", path, raw)
		}
	}

	// Cuenta dada de baja: el perfil público no muestra foto ni bio.
	u.Avatar, u.Bio, u.Status = &images.Image{PublicID: "p"}, &bio, domain.StatusDeactivated
	if _, raw := read(hs.do(http.MethodGet, "/api/v1/users/"+ana.ID, "", authz), "baja"); raw["avatar"] != nil || raw["bio"] != nil {
		t.Errorf("tras la baja = %v", raw)
	}
}
