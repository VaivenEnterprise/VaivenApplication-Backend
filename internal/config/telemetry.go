package config

import (
	"strconv"
	"time"
)

// Telemetry configura las trazas de OpenTelemetry (spec 027, fase 2).
type Telemetry struct {
	// Enabled activa las trazas (TRACES_ENABLED, true por defecto: no tienen
	// costo y caben en el tope de ingesta).
	Enabled bool
	// SampleRatio es la fracción de trazas normales que se guardan
	// (TRACE_SAMPLE_RATIO, 0 a 1; 0.05 por defecto).
	SampleRatio float64
	// SlowThreshold: una petición más lenta se guarda siempre
	// (TRACE_SLOW_THRESHOLD, 1500ms por defecto).
	SlowThreshold time.Duration
}

func loadTelemetry(r *reader) Telemetry {
	t := Telemetry{
		Enabled:       r.boolean("TRACES_ENABLED", true),
		SampleRatio:   0.05,
		SlowThreshold: r.duration("TRACE_SLOW_THRESHOLD", 1500*time.Millisecond),
	}
	if raw, ok := r.value("TRACE_SAMPLE_RATIO"); ok {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || v < 0 || v > 1 {
			r.fail("TRACE_SAMPLE_RATIO", "debe ser un número entre 0 y 1")
		} else {
			t.SampleRatio = v
		}
	}
	if t.SlowThreshold <= 0 {
		r.fail("TRACE_SLOW_THRESHOLD", "debe ser mayor que 0")
	}
	return t
}
