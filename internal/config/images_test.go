package config

import (
	"fmt"
	"strings"
	"testing"
)

func TestImagesConfig(t *testing.T) {
	e := valid()
	e["IMAGE_MAX_BYTES"] = "1048576"
	e["IMAGE_SIGNATURE_PER_HOUR"] = "5"
	cfg, err := load(e.lookup)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Images.MaxBytes != 1048576 || cfg.Images.SignaturesPerHour != 5 {
		t.Errorf("Images = %+v", cfg.Images)
	}
	for _, key := range []string{"IMAGE_MAX_BYTES", "IMAGE_SIGNATURE_PER_HOUR"} {
		e := valid()
		e[key] = "-1"
		if _, err := load(e.lookup); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("%s=-1: err = %v", key, err)
		}
	}
}

func TestContentSafetyConfig(t *testing.T) { // spec 025, fase 2, RF-25
	cfg, err := load(valid().lookup)
	if err != nil || cfg.Images.ContentSafety.Enabled() || cfg.Images.ContentSafety.MinSeverity != 4 {
		t.Fatalf("por defecto apagado: %+v, %v", cfg.Images.ContentSafety, err)
	}
	e := valid()
	e["CONTENT_SAFETY_ENDPOINT"] = "https://vaiven-cs.cognitiveservices.azure.com/"
	e["CONTENT_SAFETY_KEY"] = "llave-de-prueba"
	e["CONTENT_SAFETY_MIN_SEVERITY"] = "2"
	cfg, err = load(e.lookup)
	cs := cfg.Images.ContentSafety
	if err != nil || !cs.Enabled() || cs.Endpoint != "https://vaiven-cs.cognitiveservices.azure.com" || cs.Key.Reveal() != "llave-de-prueba" || cs.MinSeverity != 2 {
		t.Fatalf("activo = %+v, %v", cs, err)
	}
	if strings.Contains(fmt.Sprintf("%v %+v", cs, cfg), "llave-de-prueba") {
		t.Error("la llave no debe imprimirse")
	}
	bad := map[string]map[string]string{
		"solo endpoint":   {"CONTENT_SAFETY_ENDPOINT": "https://a.cognitiveservices.azure.com"},
		"solo llave":      {"CONTENT_SAFETY_KEY": "k"},
		"http":            {"CONTENT_SAFETY_ENDPOINT": "http://a.cognitiveservices.azure.com", "CONTENT_SAFETY_KEY": "k"},
		"otro dominio":    {"CONTENT_SAFETY_ENDPOINT": "https://evil.example.com", "CONTENT_SAFETY_KEY": "k"},
		"sufijo falso":    {"CONTENT_SAFETY_ENDPOINT": "https://a.cognitiveservices.azure.com.evil.com", "CONTENT_SAFETY_KEY": "k"},
		"con ruta":        {"CONTENT_SAFETY_ENDPOINT": "https://a.cognitiveservices.azure.com/x", "CONTENT_SAFETY_KEY": "k"},
		"con query":       {"CONTENT_SAFETY_ENDPOINT": "https://a.cognitiveservices.azure.com?x=1", "CONTENT_SAFETY_KEY": "k"},
		"con puerto":      {"CONTENT_SAFETY_ENDPOINT": "https://a.cognitiveservices.azure.com:8443", "CONTENT_SAFETY_KEY": "k"},
		"umbral inválido": {"CONTENT_SAFETY_MIN_SEVERITY": "3"},
	}
	for name, vars := range bad {
		e := valid()
		for k, v := range vars {
			e[k] = v
		}
		if _, err := load(e.lookup); err == nil || !strings.Contains(err.Error(), "CONTENT_SAFETY") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
