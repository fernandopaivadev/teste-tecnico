package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"seatreservation/internal/database"
	"seatreservation/internal/models"
	"seatreservation/internal/renderer"
	"seatreservation/internal/services"
)

type APIController struct {
	renderer *renderer.TemplateRenderer
}

func NewAPIController(renderer *renderer.TemplateRenderer) *APIController {
	return &APIController{renderer: renderer}
}

// Index renders the seat map page for the seeded travel (VG-1).
func (c *APIController) Index(w http.ResponseWriter, r *http.Request) {
	var travel models.Travel
	if err := database.DB.First(&travel).Error; err != nil {
		http.Error(w, "viagem não encontrada", http.StatusNotFound)
		return
	}

	seats, err := services.SeatMap(travel.ID)
	if err != nil {
		http.Error(w, "erro interno do servidor", http.StatusInternalServerError)
		return
	}

	_ = c.renderer.RenderHTML(w, http.StatusOK, "index", map[string]any{
		"Title":      "Reserva de Poltrona",
		"TravelID":   travel.ID,
		"TravelCode": travel.Code,
		"Origin":     travel.Origin,
		"Destination": travel.Destination,
		"DepartureAt": travel.DepartureAt.Format("02/01/2006 15:04"),
		"Price":      travel.Price,
		"Seats":      seats,
	})
}

// ReservationPage renders the reservation detail page.
func (c *APIController) ReservationPage(w http.ResponseWriter, r *http.Request) {
	code := pathParam(r, "code")

	res, err := services.GetReservation(code)
	if err != nil {
		_ = c.renderer.RenderHTML(w, http.StatusNotFound, "reserva", map[string]any{
			"Title": "Reserva não encontrada",
			"Error": "Reserva não encontrada",
			"Code":  code,
		})
		return
	}

	_ = c.renderer.RenderHTML(w, http.StatusOK, "reserva", map[string]any{
		"Title":      "Minha Reserva",
		"Code":       res.Code,
		"Status":     res.Status,
		"Price":      res.Price,
		"SeatNumber": res.SeatNumber,
		"ExpiresAt":  res.ExpiresAt.Format(timeFormat),
	})
}

// ListSeats responds with the current seat map for a travel.
func (c *APIController) ListSeats(w http.ResponseWriter, r *http.Request) {
	travelID, err := parseUint(pathParam(r, "id"))
	if err != nil {
		respondError(w, http.StatusBadRequest, "id de viagem inválido")
		return
	}

	var travel models.Travel
	if err := database.DB.First(&travel, travelID).Error; err != nil {
		respondError(w, http.StatusNotFound, "viagem não encontrada")
		return
	}

	seats, err := services.SeatMap(travel.ID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "erro interno do servidor")
		return
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"travel": travel,
		"seats":  seats,
	})
}

// CreateReservation creates a pending reservation for a seat.
func (c *APIController) CreateReservation(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TravelID uint `json:"travel_id"`
		SeatID   uint `json:"seat_id"`
	}
	if err := decodeBody(w, r, &req); err != nil {
		return
	}
	if req.TravelID == 0 || req.SeatID == 0 {
		respondError(w, http.StatusBadRequest, "travel_id e seat_id são obrigatórios")
		return
	}

	res, err := services.CreateReservation(req.TravelID, req.SeatID)
	if err != nil {
		switch {
		case errors.Is(err, services.ErrTravelNotFound):
			respondError(w, http.StatusNotFound, "viagem não encontrada")
		case errors.Is(err, services.ErrSeatNotFound):
			respondError(w, http.StatusNotFound, "poltrona não encontrada")
		case errors.Is(err, services.ErrSeatUnavailable):
			respondError(w, http.StatusConflict, "poltrona indisponível")
		default:
			respondError(w, http.StatusInternalServerError, "erro interno do servidor")
		}
		return
	}

	respondJSON(w, http.StatusCreated, map[string]any{"reservation": res})
}

// GetReservation responds with the current status of a reservation.
func (c *APIController) GetReservation(w http.ResponseWriter, r *http.Request) {
	res, err := services.GetReservation(pathParam(r, "code"))
	if err != nil {
		respondError(w, http.StatusNotFound, "reserva não encontrada")
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{"reservation": res})
}

// PaymentWebhook receives payment callbacks from the external gateway.
func (c *APIController) PaymentWebhook(w http.ResponseWriter, r *http.Request) {
	var req struct {
		EventID         string `json:"event_id"`
		ReservationCode string `json:"reserva_id"`
		PaymentID       string `json:"payment_id"`
		Status          string `json:"status"`
	}
	if err := decodeBody(w, r, &req); err != nil {
		return
	}
	if req.EventID == "" || req.ReservationCode == "" {
		respondError(w, http.StatusBadRequest, "event_id e reserva_id são obrigatórios")
		return
	}

	ev := models.ReceivedEvent{
		EventID:         req.EventID,
		ReservationCode: req.ReservationCode,
		PaymentID:       req.PaymentID,
		Status:          req.Status,
	}

	var outcome services.PaymentOutcome
	if err := services.ProcessPaymentEvent(ev, &outcome); err != nil {
		respondError(w, http.StatusInternalServerError, "erro interno do servidor")
		return
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"result":         outcome,
		"reservation_id": req.ReservationCode,
	})
}

const timeFormat = "02/01/2006 15:04"

func respondJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func respondError(w http.ResponseWriter, status int, message string) {
	respondJSON(w, status, map[string]string{"error": message})
}

func decodeBody(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		respondError(w, http.StatusBadRequest, "json inválido")
		return err
	}
	return nil
}

func parseUint(s string) (uint, error) {
	n, err := strconv.ParseUint(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return 0, err
	}
	return uint(n), nil
}