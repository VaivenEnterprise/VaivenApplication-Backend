//go:build integration

package http

import (
	"testing"
	"time"

	bookings "github.com/VaivenEnterprise/VaivenApplication-Backend/internal/bookings/domain"
)

// SPEC-20 T017: un usuario sin rol de administración no agrega notas a una incidencia.
func TestIntegrationAdminNotesRequireAdmin(t *testing.T) {
	tr := newTrust(t)
	b := tr.seed(bookings.StatusInProgress, 0)
	inc := tr.expect(201, tr.requester, "user", "POST", "/bookings/"+b+"/incidents", incidentBody)
	id, _ := inc["id"].(string)
	notes := `{"text":"Revisar historial.","visibleToParties":true}`

	tr.expect(401, "", "", "POST", "/admin/incidents/"+id+"/notes", notes)
	// Ni las partes de la reserva ni un tercero con rol de usuario.
	for _, who := range []string{tr.requester, tr.owner, tr.admin} {
		tr.expect(403, who, "user", "POST", "/admin/incidents/"+id+"/notes", notes)
	}

	// La incidencia sigue sin notas: ni el dueño ni el solicitante ven alguna.
	for _, who := range []string{tr.requester, tr.owner} {
		got := tr.expect(200, who, "user", "GET", "/incidents/"+id, "")
		if n, _ := got["notes"].([]any); len(n) != 0 {
			t.Errorf("%s ve notas que un no administrador no pudo escribir: %v", who, n)
		}
	}
	// El administrador real sí puede.
	tr.expect(200, tr.admin, "admin", "POST", "/admin/incidents/"+id+"/notes", notes)
}

// SPEC-20 T017: una persona ajena a la reserva no consulta la calificación ni abre incidencias.
func TestIntegrationThirdPartyRatingStatusAndIncident(t *testing.T) {
	tr := newTrust(t)
	done := tr.seed(bookings.StatusCompleted, 24*time.Hour)
	open := tr.seed(bookings.StatusInProgress, 0)

	// Con una reserva completada real, el tercero no ve el estado de calificación...
	tr.expect(404, tr.admin, "user", "GET", "/bookings/"+done+"/rating-status", "")
	tr.expect(404, "tercero", "user", "GET", "/bookings/"+done+"/rating-status", "")
	// ...y las partes sí.
	for _, who := range []string{tr.owner, tr.requester} {
		tr.expect(200, who, "user", "GET", "/bookings/"+done+"/rating-status", "")
	}
	// Un administrador tampoco es parte de la reserva.
	tr.expect(404, tr.admin, "admin", "GET", "/bookings/"+done+"/rating-status", "")

	// El tercero no abre incidencias sobre una reserva ajena, y no queda ninguna creada.
	tr.expect(404, tr.admin, "user", "POST", "/bookings/"+open+"/incidents", incidentBody)
	tr.expect(404, "tercero", "user", "POST", "/bookings/"+open+"/incidents", incidentBody)
	list := tr.expect(200, tr.admin, "admin", "GET", "/admin/incidents", "")
	if items, _ := list["items"].([]any); len(items) != 0 {
		t.Errorf("el tercero no debe dejar incidencias: %v", items)
	}
	mine := tr.expect(200, "tercero", "user", "GET", "/me/incidents", "")
	if items, _ := mine["items"].([]any); len(items) != 0 {
		t.Errorf("el tercero no debe ver incidencias: %v", items)
	}
}
