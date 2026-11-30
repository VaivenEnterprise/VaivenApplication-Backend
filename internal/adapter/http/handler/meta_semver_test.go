package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// El campo semver es opcional: aparece solo si hay versión semántica y no
// altera el resto del contrato de /api/v1/meta.
func TestMetaSemVerOptional(t *testing.T) {
	fixed := time.Date(2026, 11, 6, 17, 30, 15, 0, time.UTC)
	cases := []struct {
		name, semver string
		wantField    bool
	}{
		{"con semver", "1.0.0", true},
		{"sin semver", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			info := MetaInfo{Name: "vaiven-backend", Version: "abc1234", Environment: "test", SemVer: tc.semver}
			meta(info, func() time.Time { return fixed })(rec, httptest.NewRequest(http.MethodGet, "/api/v1/meta", nil))

			var raw map[string]json.RawMessage
			if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
				t.Fatal(err)
			}
			got, present := raw["semver"]
			if present != tc.wantField {
				t.Fatalf("semver presente = %v, want %v", present, tc.wantField)
			}
			if present && string(got) != `"1.0.0"` {
				t.Errorf("semver = %s", got)
			}
			if string(raw["version"]) != `"abc1234"` {
				t.Errorf("version = %s; debe conservar el SHA", raw["version"])
			}
		})
	}
}
