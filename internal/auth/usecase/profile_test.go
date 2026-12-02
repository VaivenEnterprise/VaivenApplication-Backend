package usecase

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/auth/domain"
	shared "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/domain"
	images "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/images/domain"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/moderation"
)

// fakeAvatars simula images.Service: verifica la carpeta como el real y
// devuelve metadatos fijos (spec 025).
type fakeAvatars struct {
	calls   int
	failErr error
	gotRefs []images.Ref
}

func (f *fakeAvatars) Signature(context.Context, string, images.Purpose) (images.UploadSignature, error) {
	return images.UploadSignature{}, nil
}

func (f *fakeAvatars) Resolve(_ context.Context, userID string, p images.Purpose, field string, refs []images.Ref) ([]images.Image, error) {
	f.calls++
	f.gotRefs = refs
	if f.failErr != nil {
		return nil, f.failErr
	}
	out := make([]images.Image, 0, len(refs))
	for i, r := range refs {
		if p != images.PurposeAvatar || !images.OwnedBy(r.PublicID, "vaiven/staging", p, userID) {
			return nil, shared.NewValidation("Revisa las imágenes marcadas.",
				shared.Detail{Field: field + "[" + string(rune('0'+i)) + "].publicId", Issue: "la imagen no es tuya o no corresponde a este uso"})
		}
		out = append(out, images.Image{PublicID: r.PublicID, Width: 10, Height: 10, Format: "jpg", Bytes: 100, Delivery: images.DeliveryPublic})
	}
	return out, nil
}

func (f *fakeAvatars) URLs(img images.Image) (images.URLs, error) {
	if img.PublicID == "rota" {
		return images.URLs{}, errors.New("sin url")
	}
	return images.URLs{URL: "https://img/" + img.PublicID, ThumbURL: "https://img/t/" + img.PublicID}, nil
}

type fakeModeration struct {
	res moderation.Result
	err error
	got []string
}

func (m *fakeModeration) Check(_ context.Context, text string) (moderation.Result, error) {
	m.got = append(m.got, text)
	return m.res, m.err
}

type profileEnv struct {
	*deleteEnv
	avatars *fakeAvatars
	mod     *fakeModeration
	id      string
}

func newProfileEnv(t *testing.T) *profileEnv {
	t.Helper()
	pe := &profileEnv{avatars: &fakeAvatars{}, mod: &fakeModeration{res: moderation.Result{Allowed: true}}}
	pe.deleteEnv = newDeleteEnv(t, func(d *Deps) { d.Avatars, d.Moderation = pe.avatars, pe.mod })
	pe.id = pe.mustRegister(t).User.ID
	return pe
}

func (pe *profileEnv) mine(name string) *images.Ref {
	return &images.Ref{PublicID: "vaiven/staging/avatar/" + pe.id + "/" + name}
}

func validationField(t *testing.T, err error) string {
	t.Helper()
	var de *shared.Error
	if !errors.As(err, &de) || de.Code != shared.CodeValidation || len(de.Details) == 0 {
		t.Fatalf("se esperaba validation_failed, llegó %v", err)
	}
	return de.Details[0].Field
}

func TestUpdateProfileAvatarLifecycle(t *testing.T) { // CA-02, CA-04, CA-05
	ctx := context.Background()
	pe := newProfileEnv(t)

	u, err := pe.svc.UpdateProfile(ctx, pe.id, ProfileChanges{Avatar: pe.mine("a1")})
	if err != nil || u.Avatar == nil || u.Avatar.PublicID != pe.mine("a1").PublicID {
		t.Fatalf("poner foto = %+v, %v", u.Avatar, err)
	}
	if len(pe.jobs.enqueued) != 0 {
		t.Errorf("la primera foto no borra nada: %+v", pe.jobs.enqueued)
	}

	// La misma foto: sin cambio y sin job (no se borra la foto vigente).
	if _, err := pe.svc.UpdateProfile(ctx, pe.id, ProfileChanges{Avatar: pe.mine("a1")}); err != nil || len(pe.jobs.enqueued) != 0 {
		t.Fatalf("misma foto = %v, jobs %+v", err, pe.jobs.enqueued)
	}

	// Reemplazar encola el borrado de la anterior.
	u, err = pe.svc.UpdateProfile(ctx, pe.id, ProfileChanges{Avatar: pe.mine("a2")})
	if err != nil || u.Avatar.PublicID != pe.mine("a2").PublicID || len(pe.jobs.enqueued) != 1 {
		t.Fatalf("reemplazar = %+v, %v, jobs %+v", u.Avatar, err, pe.jobs.enqueued)
	}
	j := pe.jobs.enqueued[0]
	if j.Kind != domain.JobImage || j.UserID != pe.id || j.Image == nil || j.Image.PublicID != pe.mine("a1").PublicID ||
		j.Image.Delivery != "upload" || j.Retention || !j.NextAttemptAt.Equal(pe.svc.now()) {
		t.Errorf("job = %+v", j)
	}

	// Quitar la foto la borra; quitarla otra vez no encola nada.
	u, err = pe.svc.UpdateProfile(ctx, pe.id, ProfileChanges{ClearAvatar: true, Avatar: pe.mine("ignorada")})
	if err != nil || u.Avatar != nil || len(pe.jobs.enqueued) != 2 || pe.jobs.enqueued[1].Image.PublicID != pe.mine("a2").PublicID {
		t.Fatalf("quitar = %+v, %v, jobs %+v", u.Avatar, err, pe.jobs.enqueued)
	}
	if _, err := pe.svc.UpdateProfile(ctx, pe.id, ProfileChanges{ClearAvatar: true}); err != nil || len(pe.jobs.enqueued) != 2 {
		t.Errorf("quitar sin foto = %v, jobs %d", err, len(pe.jobs.enqueued))
	}
	if pe.avatars.calls != 3 {
		t.Errorf("Resolve debe llamarse solo al poner foto: %d", pe.avatars.calls)
	}
}

func TestUpdateProfileAvatarRejectsOthersImages(t *testing.T) { // CA-03 (IDOR)
	ctx := context.Background()
	pe := newProfileEnv(t)
	cases := map[string]string{
		"de otra persona": "vaiven/staging/avatar/0123456789abcdef01234567/x",
		"foto de objeto":  "vaiven/staging/item_photo/" + pe.id + "/x",
		"evidencia":       "vaiven/staging/evidence/" + pe.id + "/x",
		"subcarpeta":      "vaiven/staging/avatar/" + pe.id + "/../x",
		"otro entorno":    "vaiven/production/avatar/" + pe.id + "/x",
	}
	for name, pid := range cases {
		_, err := pe.svc.UpdateProfile(ctx, pe.id, ProfileChanges{Avatar: &images.Ref{PublicID: pid}, Bio: ptr("no se guarda")})
		if f := validationField(t, err); f != "avatar.publicId" {
			t.Errorf("%s: campo = %q", name, f)
		}
	}
	u := pe.users.byID[pe.id]
	if u.Avatar != nil || u.Bio != nil || len(pe.jobs.enqueued) != 0 {
		t.Errorf("nada debe cambiar: %+v, jobs %+v", u, pe.jobs.enqueued)
	}
}

func TestUpdateProfileAvatarFailures(t *testing.T) {
	ctx := context.Background()
	pe := newProfileEnv(t)
	if _, err := pe.svc.UpdateProfile(ctx, pe.id, ProfileChanges{Avatar: pe.mine("a1")}); err != nil {
		t.Fatal(err)
	}

	// Cloudinary caído: 503 y nada cambia.
	pe.avatars.failErr = images.ErrUnavailable
	_, err := pe.svc.UpdateProfile(ctx, pe.id, ProfileChanges{Avatar: pe.mine("a2"), DisplayName: ptr("Otro")})
	var de *shared.Error
	if !errors.As(err, &de) || de.Code != shared.CodeUnavailable {
		t.Fatalf("Cloudinary caído = %v", err)
	}
	pe.avatars.failErr = nil
	if u := pe.users.byID[pe.id]; u.Avatar.PublicID != pe.mine("a1").PublicID || u.DisplayName == "Otro" {
		t.Errorf("no debe cambiar: %+v", u)
	}

	// Sin bandeja de salida no se puede garantizar el borrado: falla y revierte.
	pe.jobs.failEnq = errors.New("bandeja caída")
	if _, err := pe.svc.UpdateProfile(ctx, pe.id, ProfileChanges{Avatar: pe.mine("a2")}); err == nil {
		t.Fatal("debe fallar si no se puede encolar el borrado")
	}
	if u := pe.users.byID[pe.id]; u.Avatar.PublicID != pe.mine("a1").PublicID {
		t.Errorf("la transacción debe revertirse: %+v", u.Avatar)
	}
	pe.jobs.failEnq = nil
	pe.svc.d.Jobs = nil
	if _, err := pe.svc.UpdateProfile(ctx, pe.id, ProfileChanges{ClearAvatar: true}); err == nil {
		t.Error("sin bandeja, quitar la foto debe fallar")
	}

	// Sin servicio de imágenes: 503.
	pe.svc.d.Avatars = nil
	if _, err := pe.svc.UpdateProfile(ctx, pe.id, ProfileChanges{Avatar: pe.mine("a3")}); !errors.As(err, &de) || de.Code != shared.CodeUnavailable {
		t.Errorf("sin servicio = %v", err)
	}
	if _, ok := pe.svc.AvatarURLs(images.Image{PublicID: "x"}); ok {
		t.Error("sin servicio no hay URL")
	}

	// Resolve devuelve un error interno.
	pe.svc.d.Avatars = pe.avatars
	pe.avatars.failErr = errors.New("falla rara")
	if _, err := pe.svc.UpdateProfile(ctx, pe.id, ProfileChanges{Avatar: pe.mine("a4")}); err == nil || errors.As(err, &de) && de.Code == shared.CodeValidation {
		t.Errorf("error interno = %v", err)
	}
}

func TestUpdateProfileBio(t *testing.T) { // CA-06, RF-05
	ctx := context.Background()
	pe := newProfileEnv(t)
	u, err := pe.svc.UpdateProfile(ctx, pe.id, ProfileChanges{Bio: ptr("  Presto taladros\r\nen Coyoacán  ")})
	if err != nil || u.Bio == nil || *u.Bio != "Presto taladros\nen Coyoacán" {
		t.Fatalf("bio = %v, %v", u.Bio, err)
	}
	if n := len(pe.mod.got); n == 0 || pe.mod.got[n-1] != "Presto taladros\nen Coyoacán" {
		t.Errorf("la moderación revisa la bio normalizada: %q", pe.mod.got)
	}
	if f := validationField(t, func() error {
		_, err := pe.svc.UpdateProfile(ctx, pe.id, ProfileChanges{Bio: ptr(strings.Repeat("a", 161))})
		return err
	}()); f != "bio" {
		t.Errorf("bio larga: campo %q", f)
	}

	// Rechazada por la moderación: 400 en bio y no cambia.
	pe.mod.res = moderation.Result{Allowed: false}
	if f := validationField(t, func() error {
		_, err := pe.svc.UpdateProfile(ctx, pe.id, ProfileChanges{Bio: ptr("texto prohibido")})
		return err
	}()); f != "bio" {
		t.Errorf("moderación: campo %q", f)
	}
	pe.mod.res = moderation.Result{Allowed: false, Reason: "lenguaje ofensivo"}
	_, err = pe.svc.UpdateProfile(ctx, pe.id, ProfileChanges{Bio: ptr("otro")})
	var de *shared.Error
	if !errors.As(err, &de) || de.Details[0].Issue != "lenguaje ofensivo" {
		t.Errorf("motivo = %v", err)
	}
	pe.mod.res, pe.mod.err = moderation.Result{Allowed: true}, errors.New("moderación caída")
	if _, err := pe.svc.UpdateProfile(ctx, pe.id, ProfileChanges{Bio: ptr("otro")}); err == nil {
		t.Error("una moderación caída no debe dejar pasar el texto")
	}
	pe.mod.err = nil
	if b := pe.users.byID[pe.id].Bio; b == nil || *b != "Presto taladros\nen Coyoacán" {
		t.Errorf("la bio no debe cambiar: %v", b)
	}

	// Vacía o null la quitan.
	for _, in := range []ProfileChanges{{Bio: ptr("   ")}, {ClearBio: true}} {
		pe.users.byID[pe.id] = func() domain.User { u := pe.users.byID[pe.id]; u.Bio = ptr("x"); return u }()
		u, err := pe.svc.UpdateProfile(ctx, pe.id, in)
		if err != nil || u.Bio != nil {
			t.Errorf("quitar bio %+v = %v, %v", in, u.Bio, err)
		}
	}
}

func TestUpdateProfileRequiresSomeField(t *testing.T) {
	pe := newProfileEnv(t)
	if f := validationField(t, func() error {
		_, err := pe.svc.UpdateProfile(context.Background(), pe.id, ProfileChanges{})
		return err
	}()); f != "body" {
		t.Errorf("campo = %q", f)
	}
	// AvatarImage del cliente se ignora: solo el caso de uso la llena.
	forged := &images.Image{PublicID: "vaiven/staging/avatar/otra/x"}
	if _, err := pe.svc.UpdateProfile(context.Background(), pe.id, ProfileChanges{AvatarImage: forged, DisplayName: ptr("Ana")}); err != nil {
		t.Fatal(err)
	}
	if pe.users.byID[pe.id].Avatar != nil {
		t.Error("AvatarImage no verificada no debe guardarse")
	}
}

func TestAvatarURLs(t *testing.T) {
	pe := newProfileEnv(t)
	if u, ok := pe.svc.AvatarURLs(images.Image{PublicID: "p"}); !ok || u.URL != "https://img/p" || u.ThumbURL != "https://img/t/p" {
		t.Errorf("URLs = %+v %v", u, ok)
	}
	if _, ok := pe.svc.AvatarURLs(images.Image{PublicID: "rota"}); ok {
		t.Error("un error de URL omite la foto")
	}
}

func TestDeleteAccountErasesAvatar(t *testing.T) { // CA-08, RF-08
	ctx := context.Background()
	pe := newProfileEnv(t)
	if _, err := pe.svc.UpdateProfile(ctx, pe.id, ProfileChanges{Avatar: pe.mine("a1"), Bio: ptr("hola")}); err != nil {
		t.Fatal(err)
	}
	if err := pe.svc.DeleteAccount(ctx, pe.id, "una-contrasena-larga"); err != nil {
		t.Fatal(err)
	}
	if len(pe.jobs.enqueued) != 1 {
		t.Fatalf("jobs = %+v", pe.jobs.enqueued)
	}
	if j := pe.jobs.enqueued[0]; j.Kind != domain.JobImage || j.Image.PublicID != pe.mine("a1").PublicID || j.Image.Delivery != "upload" {
		t.Errorf("job de la foto de perfil = %+v", j)
	}
	u := pe.users.byID[pe.id]
	if u.Avatar != nil || u.Bio != nil || u.Phone != nil || u.Public().Avatar != nil {
		t.Errorf("tras la baja = %+v", u)
	}
	// Editar después de la baja: la sesión ya no vale.
	if _, err := pe.svc.UpdateProfile(ctx, pe.id, ProfileChanges{Bio: ptr("x")}); !domain.Is(err, domain.ErrInvalidSession) {
		t.Errorf("tras la baja = %v", err)
	}
}

func TestDisplayNameIsModerated(t *testing.T) { // spec 025, fase 2, RF-29
	ctx := context.Background()
	pe := newProfileEnv(t)
	pe.mod.res = moderation.Result{Allowed: false, Reason: "Contiene contenido no permitido: lenguaje ofensivo."}
	_, err := pe.svc.UpdateProfile(ctx, pe.id, ProfileChanges{DisplayName: ptr("Algo ofensivo")})
	if f := validationField(t, err); f != "displayName" {
		t.Errorf("PATCH /me: campo %q", f)
	}
	in := validRegister()
	in.Email = "otra@example.com"
	_, err = pe.svc.Register(ctx, in)
	if f := validationField(t, err); f != "displayName" {
		t.Errorf("registro: campo %q", f)
	}
	if _, err := pe.users.ByEmail(ctx, "otra@example.com"); err == nil {
		t.Error("no debe crearse la cuenta")
	}
	pe.mod.res, pe.mod.err = moderation.Result{Allowed: true}, errors.New("moderación caída")
	if _, err := pe.svc.Register(ctx, in); err == nil {
		t.Error("una moderación caída no debe dejar pasar el nombre")
	}
	// Con el filtro real (spec 011 + fase 2).
	real := newEnv(t, func(d *Deps) { d.Moderation = moderation.NewFilter() })
	in.DisplayName = "p3nd3j0"
	if _, err := real.svc.Register(ctx, in); validationField(t, err) != "displayName" {
		t.Errorf("nombre ofuscado = %v", err)
	}
	in.DisplayName = "Ana López"
	if _, err := real.svc.Register(ctx, in); err != nil {
		t.Errorf("nombre normal = %v", err)
	}
}
