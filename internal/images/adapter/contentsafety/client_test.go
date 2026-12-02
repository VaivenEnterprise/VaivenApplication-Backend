package contentsafety

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const testKey = "llave-de-prueba-no-real"

// fakeAzure simula Cloudinary (GET de la imagen) y Content Safety (POST).
type fakeAzure struct {
	mu        sync.Mutex
	status    int
	body      string
	image     []byte
	imageCode int
	analyzed  int
	gotKey    string
	gotReq    analyzeRequest
	gotQuery  string
}

func newFake(t *testing.T) (*fakeAzure, *httptest.Server) {
	t.Helper()
	f := &fakeAzure{status: http.StatusOK, image: []byte("jpeg-bytes"), imageCode: http.StatusOK,
		body: `{"categoriesAnalysis":[{"category":"Hate","severity":0},{"category":"SelfHarm","severity":0},{"category":"Sexual","severity":2},{"category":"Violence","severity":0}]}`}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /nube/", func(w http.ResponseWriter, _ *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		w.WriteHeader(f.imageCode)
		_, _ = w.Write(f.image)
	})
	mux.HandleFunc("POST /contentsafety/image:analyze", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.analyzed++
		f.gotKey = r.Header.Get("Ocp-Apim-Subscription-Key")
		f.gotQuery = r.URL.RawQuery
		_ = json.NewDecoder(r.Body).Decode(&f.gotReq)
		w.WriteHeader(f.status)
		_, _ = fmt.Fprint(w, f.body)
	})
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	return f, srv
}

func newClient(t *testing.T, srv *httptest.Server, min int) *Client {
	t.Helper()
	c, err := New(srv.URL+"/", testKey, "nube", min, WithHTTPClient(srv.Client()), WithImagePrefix(srv.URL+"/nube/"))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestScanCleanAndFlagged(t *testing.T) { // RF-20, RF-21
	f, srv := newFake(t)
	c := newClient(t, srv, 4)
	img := srv.URL + "/nube/image/upload/x/vaiven/test/avatar/u1/a.jpg"

	v, err := c.Scan(context.Background(), img)
	if err != nil || v.Flagged || v.Category != "" || v.Severity != 2 {
		t.Fatalf("limpia = %+v, %v", v, err)
	}
	if f.gotKey != testKey || f.gotQuery != "api-version="+APIVersion || f.gotReq.OutputType != "FourSeverityLevels" ||
		strings.Join(f.gotReq.Categories, ",") != "Hate,SelfHarm,Sexual,Violence" {
		t.Errorf("petición = key %q query %q %+v", f.gotKey, f.gotQuery, f.gotReq)
	}
	if raw, _ := base64.StdEncoding.DecodeString(f.gotReq.Image.Content); !bytes.Equal(raw, f.image) {
		t.Error("la imagen debe ir en base64")
	}

	f.body = `{"categoriesAnalysis":[{"category":"Hate","severity":0},{"category":"Sexual","severity":6},{"category":"Violence","severity":4}]}`
	if v, err := c.Scan(context.Background(), img); err != nil || !v.Flagged || v.Category != "Sexual" || v.Severity != 6 {
		t.Errorf("marcada = %+v, %v", v, err)
	}
	// Umbral 2: la gravedad baja ya se rechaza; umbral 6: la 4 pasa.
	f.body = `{"categoriesAnalysis":[{"category":"Violence","severity":2}]}`
	if v, _ := newClient(t, srv, 2).Scan(context.Background(), img); !v.Flagged || v.Category != "Violence" {
		t.Errorf("umbral 2 = %+v", v)
	}
	f.body = `{"categoriesAnalysis":[{"category":"Violence","severity":4}]}`
	if v, _ := newClient(t, srv, 6).Scan(context.Background(), img); v.Flagged {
		t.Errorf("umbral 6 = %+v", v)
	}
}

func TestScanFailsClosed(t *testing.T) { // RF-23
	f, srv := newFake(t)
	c := newClient(t, srv, 4)
	img := srv.URL + "/nube/a.jpg"
	cases := map[string]func(){
		"cuota agotada (429)": func() {
			f.status, f.body = http.StatusTooManyRequests, `{"error":{"code":"x","message":"llave `+testKey+`"}}`
		},
		"Azure caído (500)": func() { f.status = http.StatusInternalServerError },
		"cuerpo inválido":   func() { f.body = `no-json` },
		"sin categorías":    func() { f.body = `{"categoriesAnalysis":[]}` },
		"sin gravedad":      func() { f.body = `{"categoriesAnalysis":[{"category":"Sexual"}]}` },
		"gravedad negativa": func() { f.body = `{"categoriesAnalysis":[{"category":"Sexual","severity":-1}]}` },
		"imagen 404":        func() { f.imageCode = http.StatusNotFound },
		"imagen vacía":      func() { f.image = nil },
		"imagen > 4 MB":     func() { f.image = bytes.Repeat([]byte("x"), MaxImageBytes+1) },
	}
	for name, setup := range cases {
		f.status, f.imageCode, f.image = http.StatusOK, http.StatusOK, []byte("jpeg")
		f.body = `{"categoriesAnalysis":[{"category":"Sexual","severity":0}]}`
		setup()
		_, err := c.Scan(context.Background(), img)
		if err == nil {
			t.Errorf("%s: debe fallar", name)
			continue
		}
		if strings.Contains(err.Error(), testKey) {
			t.Errorf("%s: el error expone la llave: %v", name, err)
		}
	}
	f.status, f.imageCode, f.image = http.StatusOK, http.StatusOK, []byte("jpeg")
	f.body = `{"categoriesAnalysis":[{"category":"Sexual","severity":0}]}`
	if _, err := c.Scan(context.Background(), img); err != nil {
		t.Fatalf("vuelve a funcionar: %v", err)
	}
	if f.image = bytes.Repeat([]byte("x"), MaxImageBytes+1); true {
		if _, err := c.Scan(context.Background(), img); !errors.Is(err, ErrImageTooLarge) {
			t.Errorf("> 4 MB = %v", err)
		}
	}
}

func TestScanOnlyDownloadsFromCloudinaryPrefix(t *testing.T) { // SSRF
	f, srv := newFake(t)
	c := newClient(t, srv, 4)
	for _, u := range []string{
		"https://169.254.169.254/latest/meta-data",
		srv.URL + "/otra-nube/a.jpg",
		srv.URL + "/nube/../otra/a.jpg",
		"http://" + strings.TrimPrefix(srv.URL, "https://") + "/nube/a.jpg",
		"",
	} {
		if _, err := c.Scan(context.Background(), u); !errors.Is(err, ErrImageURL) {
			t.Errorf("Scan(%q) = %v", u, err)
		}
	}
	if f.analyzed != 0 {
		t.Error("no debe llamar a Azure")
	}
	// Con New sin opciones, el prefijo es res.cloudinary.com/<nube>/.
	d, err := New("https://x.cognitiveservices.azure.com", testKey, "nube", 4)
	if err != nil || d.imagePrefix != "https://res.cloudinary.com/nube/" {
		t.Errorf("prefijo = %q, %v", d.imagePrefix, err)
	}
}

func TestScanTransportErrorHidesURL(t *testing.T) {
	_, srv := newFake(t)
	c := newClient(t, srv, 4)
	srv.Close()
	_, err := c.Scan(context.Background(), srv.URL+"/nube/vaiven/test/avatar/u1/secreto.jpg")
	if err == nil || strings.Contains(err.Error(), "secreto") || strings.Contains(err.Error(), testKey) {
		t.Errorf("error = %v", err)
	}
}

func TestNewValidatesConfig(t *testing.T) {
	for name, args := range map[string]struct {
		endpoint, key, cloud string
		min                  int
	}{
		"http":           {"http://x.cognitiveservices.azure.com", testKey, "nube", 4},
		"sin host":       {"https://", testKey, "nube", 4},
		"con query":      {"https://x.cognitiveservices.azure.com?a=1", testKey, "nube", 4},
		"con usuario":    {"https://u:p@x.cognitiveservices.azure.com", testKey, "nube", 4},
		"sin llave":      {"https://x.cognitiveservices.azure.com", "", "nube", 4},
		"sin nube":       {"https://x.cognitiveservices.azure.com", testKey, "", 4},
		"nube con barra": {"https://x.cognitiveservices.azure.com", testKey, "a/b", 4},
		"umbral 3":       {"https://x.cognitiveservices.azure.com", testKey, "nube", 3},
		"umbral 0":       {"https://x.cognitiveservices.azure.com", testKey, "nube", 0},
	} {
		if _, err := New(args.endpoint, args.key, args.cloud, args.min); !errors.Is(err, ErrConfig) {
			t.Errorf("%s: err = %v", name, err)
		} else if strings.Contains(err.Error(), testKey) {
			t.Errorf("%s: el error expone la llave", name)
		}
	}
	c, _ := New("https://x.cognitiveservices.azure.com/", testKey, "nube", 4)
	for _, s := range []string{c.String(), fmt.Sprintf("%v %+v %#v", c, c, c)} {
		if strings.Contains(s, testKey) || !strings.Contains(s, "[REDACTED]") {
			t.Errorf("imprime la llave: %s", s)
		}
	}
	if c.endpoint != "https://x.cognitiveservices.azure.com" {
		t.Errorf("endpoint = %q", c.endpoint)
	}
}
