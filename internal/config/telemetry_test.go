package config

import (
	"strings"
	"testing"
	"time"
)

func TestTelemetryConfig(t *testing.T) { // spec 027, RF-07
	cfg, err := load(valid().lookup)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Telemetry.Enabled || cfg.Telemetry.SampleRatio != 0.05 || cfg.Telemetry.SlowThreshold != 1500*time.Millisecond {
		t.Errorf("por defecto = %+v", cfg.Telemetry)
	}
	e := valid()
	e["TRACES_ENABLED"], e["TRACE_SAMPLE_RATIO"], e["TRACE_SLOW_THRESHOLD"] = "false", "0.5", "2s"
	cfg, err = load(e.lookup)
	if err != nil || cfg.Telemetry.Enabled || cfg.Telemetry.SampleRatio != 0.5 || cfg.Telemetry.SlowThreshold != 2*time.Second {
		t.Errorf("configurado = %+v, %v", cfg.Telemetry, err)
	}
	for key, v := range map[string]string{"TRACE_SAMPLE_RATIO": "1.5", "TRACE_SLOW_THRESHOLD": "0s"} {
		e := valid()
		e[key] = v
		if _, err := load(e.lookup); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("%s=%s: err = %v", key, v, err)
		}
	}
	e = valid()
	e["TRACE_SAMPLE_RATIO"] = "x"
	if _, err := load(e.lookup); err == nil {
		t.Error("TRACE_SAMPLE_RATIO no numérico debe fallar")
	}
}
