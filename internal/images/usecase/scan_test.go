package usecase

import (
	"context"
	"errors"
	"testing"

	shared "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/domain"
	"github.com/VaivenEnterprise/VaivenApplication-Backend/internal/images/domain"
)

// fakeScanner marca las imágenes de flagged y falla con err.
type fakeScanner struct {
	flagged map[string]bool
	err     error
	scanned []string
}

func (f *fakeScanner) Scan(_ context.Context, img domain.Image) (ScanVerdict, error) {
	f.scanned = append(f.scanned, img.PublicID)
	if f.err != nil {
		return ScanVerdict{}, f.err
	}
	if f.flagged[img.PublicID] {
		return ScanVerdict{Flagged: true, Category: "Sexual"}, nil
	}
	return ScanVerdict{}, nil
}

type fakeRemover struct {
	deleted []string
	err     error
}

func (f *fakeRemover) Delete(_ context.Context, typ, id string) error {
	f.deleted = append(f.deleted, typ+":"+id)
	return f.err
}

func TestResolveScansSensitiveImages(t *testing.T) { // spec 025, fase 2: CA-20
	ctx := context.Background()
	a, b := pid(domain.PurposeItemPhoto, "u1", "a"), pid(domain.PurposeItemPhoto, "u1", "b")
	res := &fakeResources{byID: map[string]ResourceInfo{a: ok("jpg", 10), b: ok("png", 10)}}
	sc, rm := &fakeScanner{flagged: map[string]bool{b: true}}, &fakeRemover{}
	s, _ := newSvc(t, res, func(d *Deps) { d.Scanner, d.Remover = sc, rm })

	_, err := s.Resolve(ctx, "u1", domain.PurposeItemPhoto, "photos", []domain.Ref{{PublicID: a}, {PublicID: b}})
	d := details(t, err)
	if len(d) != 1 || d["photos[1].publicId"] != issueSensitive {
		t.Errorf("detalles = %v", d)
	}
	if len(rm.deleted) != 1 || rm.deleted[0] != "upload:"+b {
		t.Errorf("la marcada debe borrarse: %v", rm.deleted)
	}
	if len(sc.scanned) != 2 {
		t.Errorf("se revisan todas: %v", sc.scanned)
	}

	// Un fallo al borrar no cambia la respuesta (mejor esfuerzo).
	rm.err = errors.New("cloudinary caído")
	if _, err := s.Resolve(ctx, "u1", domain.PurposeItemPhoto, "photos", []domain.Ref{{PublicID: b}}); details(t, err)["photos[0].publicId"] != issueSensitive {
		t.Errorf("err = %v", err)
	}
	// Sin Remover tampoco falla.
	s2, _ := newSvc(t, res, func(d *Deps) { d.Scanner = sc })
	if _, err := s2.Resolve(ctx, "u1", domain.PurposeItemPhoto, "photos", []domain.Ref{{PublicID: b}}); err == nil {
		t.Error("debe rechazarse")
	}

	// Limpias: se aceptan.
	sc.flagged = nil
	if imgs, err := s.Resolve(ctx, "u1", domain.PurposeItemPhoto, "photos", []domain.Ref{{PublicID: a}, {PublicID: b}}); err != nil || len(imgs) != 2 {
		t.Errorf("limpias = %v, %v", imgs, err)
	}

	// Avatar también se revisa.
	av := pid(domain.PurposeAvatar, "u1", "av")
	res.byID[av] = ok("webp", 10)
	sc.flagged = map[string]bool{av: true}
	if _, err := s.Resolve(ctx, "u1", domain.PurposeAvatar, "avatar", []domain.Ref{{PublicID: av}}); details(t, err)["avatar[0].publicId"] != issueSensitive {
		t.Errorf("avatar = %v", err)
	}
}

func TestResolveScanFailsClosed(t *testing.T) { // CA-21
	a := pid(domain.PurposeItemPhoto, "u1", "a")
	res := &fakeResources{byID: map[string]ResourceInfo{a: ok("jpg", 10)}}
	rm := &fakeRemover{}
	s, _ := newSvc(t, res, func(d *Deps) { d.Scanner, d.Remover = &fakeScanner{err: errors.New("429")}, rm })
	_, err := s.Resolve(context.Background(), "u1", domain.PurposeItemPhoto, "photos", []domain.Ref{{PublicID: a}})
	var de *shared.Error
	if !errors.As(err, &de) || de.Code != shared.CodeUnavailable {
		t.Fatalf("err = %v, want service_unavailable", err)
	}
	if len(rm.deleted) != 0 {
		t.Error("si no se pudo revisar, no se borra")
	}
}

func TestResolveSkipsScanForEvidenceAndWhenDisabled(t *testing.T) { // CA-22, CA-23
	e := pid(domain.PurposeEvidence, "u1", "e")
	a := pid(domain.PurposeItemPhoto, "u1", "a")
	res := &fakeResources{byID: map[string]ResourceInfo{e: ok("png", 10), a: ok("jpg", 10)}}
	sc := &fakeScanner{flagged: map[string]bool{e: true}}
	s, _ := newSvc(t, res, func(d *Deps) { d.Scanner = sc })
	if _, err := s.Resolve(context.Background(), "u1", domain.PurposeEvidence, "evidence", []domain.Ref{{PublicID: e}}); err != nil || len(sc.scanned) != 0 {
		t.Errorf("evidencia = %v, revisadas %v", err, sc.scanned)
	}
	off, _ := newSvc(t, res)
	if _, err := off.Resolve(context.Background(), "u1", domain.PurposeItemPhoto, "photos", []domain.Ref{{PublicID: a}}); err != nil {
		t.Errorf("apagado = %v", err)
	}
	if !domain.PurposeItemPhoto.Moderated() || !domain.PurposeAvatar.Moderated() || domain.PurposeEvidence.Moderated() {
		t.Error("Moderated")
	}
}
