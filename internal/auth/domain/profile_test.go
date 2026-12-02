package domain

import (
	"strings"
	"testing"
	"time"

	images "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/images/domain"
)

func TestNormalizeBio(t *testing.T) {
	if got := NormalizeBio("  hola\r\nmundo \n "); got != "hola\nmundo" {
		t.Errorf("NormalizeBio = %q", got)
	}
	if got := NormalizeBio(" \r\n\t "); got != "" {
		t.Errorf("vacía = %q", got)
	}
}

func TestValidateBio(t *testing.T) { // spec 025, RF-05, C-2
	ok := []string{"a", strings.Repeat("ñ", MaxBioLen), "línea 1\nlínea 2\nlínea 3", "Presto taladros 🔧"}
	for _, b := range ok {
		if d := ValidateBio(b); d != nil {
			t.Errorf("ValidateBio(%q) = %v", b, d)
		}
	}
	bad := map[string]string{
		"":                              "de 1 a 160",
		strings.Repeat("a", 161):        "de 1 a 160",
		"1\n2\n3\n4":                    "3 líneas",
		"tab\taquí":                     "no permitidos",
		"nulo\x00":                      "no permitidos",
		"separador\u2028":               "no permitidos",
		string([]byte{0xff, 0xfe, 'a'}): "texto inválido",
	}
	for b, issue := range bad {
		d := ValidateBio(b)
		if len(d) != 1 || d[0].Field != "bio" || !strings.Contains(d[0].Issue, issue) {
			t.Errorf("ValidateBio(%q) = %v, want %q", b, d, issue)
		}
	}
}

func TestPublicAvatarAndBio(t *testing.T) { // spec 025, RF-07, RF-08
	bio := "Hola"
	img := &images.Image{PublicID: "vaiven/staging/avatar/u1/x", Delivery: images.DeliveryPublic}
	u := User{ID: "u1", DisplayName: "Ana", Status: StatusActive, Avatar: img, Bio: &bio, CreatedAt: time.Unix(0, 0)}
	if p := u.Public(); p.Avatar != img || p.Bio == nil || *p.Bio != "Hola" {
		t.Errorf("activa = %+v", p)
	}
	u.Status = StatusDeactivated
	if p := u.Public(); p.Avatar != nil || p.Bio != nil || p.DisplayName != DeletedDisplayName {
		t.Errorf("dada de baja = %+v", p)
	}
}
