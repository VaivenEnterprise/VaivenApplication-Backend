//go:build integration

package http

import (
	"sync"
	"testing"

	bookings "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/bookings/domain"
)

// SPEC-20 T016: etapa inválida con datos reales y confirmaciones concurrentes.
func TestIntegrationConfirmInvalidStage(t *testing.T) {
	f := newFlow(t)
	today := f.today()
	id := f.seed("i", bookings.StatusAccepted, today, today, nil)
	f.expect(404, "own", "POST", "/bookings/"+id+"/payments/bogus/confirm", "")
	f.expect(404, "own", "POST", "/bookings/"+id+"/payments/return/confirm", "") // no existe esa etapa en la reserva
	// Un cuerpo basura se ignora: el pago reportado se confirma igual.
	f.expect(200, "req", "POST", "/bookings/"+id+"/payments/delivery/report", `{}`)
	f.expect(200, "own", "POST", "/bookings/"+id+"/payments/delivery/confirm", `{`)
}

// Dos o más confirmaciones del propietario a la vez: exactamente una se aplica y avisa una sola vez.
func TestIntegrationConcurrentConfirmsOnlyOneWins(t *testing.T) {
	f := newFlow(t)
	today := f.today()
	id := f.seed("i", bookings.StatusAccepted, today, today, nil)
	f.expect(200, "req", "POST", "/bookings/"+id+"/payments/delivery/report", `{}`)

	const n = 10
	codes := make([]int, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			codes[i], _ = f.call("own", "POST", "/bookings/"+id+"/payments/delivery/confirm", "")
		}()
	}
	close(start)
	wg.Wait()
	wins := 0
	for _, c := range codes {
		switch c {
		case 200:
			wins++
		case 409:
		default:
			t.Errorf("código inesperado %d", c)
		}
	}
	if wins != 1 {
		t.Fatalf("200 = %d, quiero 1", wins)
	}
	if got := f.not.count("payment_confirmed:req"); got != 1 {
		t.Errorf("avisos = %d, quiero 1", got)
	}
	b := f.expect(200, "own", "GET", "/bookings/"+id, "")
	if b["payments"].([]any)[0].(map[string]any)["status"] != "confirmed" {
		t.Errorf("Booking = %v", b)
	}
}
