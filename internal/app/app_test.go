package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"seatreservation/internal/config"
	"seatreservation/internal/database"
	"seatreservation/internal/models"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// setupTest spins up a fresh server over a throwaway SQLite database. The
// scenario is exercised strictly over HTTP on the same routes the app exposes.
func setupTest(t *testing.T) *httptest.Server {
	t.Helper()

	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{
		Logger: logger.Discard, TranslateError: true,
	})
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	db.Exec("PRAGMA journal_mode = WAL")
	db.Exec("PRAGMA busy_timeout = 5000")

	database.DB = db
	if err := db.AutoMigrate(&models.Travel{}, &models.Seat{}, &models.Reservation{}, &models.ReceivedEvent{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := db.Exec(`
		CREATE UNIQUE INDEX IF NOT EXISTS idx_unique_pending_reservation_per_seat
		ON reservations(seat_id) WHERE status = 'pending'
	`).Error; err != nil {
		t.Fatalf("partial index: %v", err)
	}
	if err := database.Seed(); err != nil {
		t.Fatalf("seed: %v", err)
	}

	srv := httptest.NewServer(NewHandler())
	t.Cleanup(srv.Close)

	interval := time.Second
	if config.ConfigVars != nil && config.ConfigVars.ExpiryInterval > 0 {
		interval = config.ConfigVars.ExpiryInterval
	}
	ctx, cancel := context.WithCancel(context.Background())
	go runExpiryLoop(ctx, interval)
	t.Cleanup(cancel)

	return srv
}

func doJSON(t *testing.T, method, url string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}

	req, err := http.NewRequest(method, url, &buf)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	defer resp.Body.Close()

	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode response (%d): %v", resp.StatusCode, err)
	}
	return resp.StatusCode, out
}

func assertStatus(t *testing.T, method, url string, want int) map[string]any {
	t.Helper()
	status, body := doJSON(t, method, url, nil)
	if status != want {
		t.Fatalf("%s %s: expected %d, got %d (body: %v)", method, url, want, status, body)
	}
	return body
}

func assertStatusBody(t *testing.T, method, url string, body any, want int) map[string]any {
	t.Helper()
	status, out := doJSON(t, method, url, body)
	if status != want {
		t.Fatalf("%s %s: expected %d, got %d (body: %v)", method, url, want, status, out)
	}
	return out
}

func reservationCode(t *testing.T, body map[string]any) string {
	t.Helper()
	res, _ := body["reservation"].(map[string]any)
	code, _ := res["code"].(string)
	if code == "" {
		t.Fatalf("missing reservation code: %v", body)
	}
	return code
}

func seatStatuses(t *testing.T, srv *httptest.Server) map[float64]string {
	t.Helper()
	assertStatus(t, "GET", srv.URL+"/api/travels/1/seats", http.StatusOK)
	_, body := doJSON(t, "GET", srv.URL+"/api/travels/1/seats", nil)
	out := map[float64]string{}
	for _, raw := range body["seats"].([]any) {
		seat := raw.(map[string]any)
		out[seat["number"].(float64)] = seat["status"].(string)
	}
	return out
}

func TestSeatMapEndpoint(t *testing.T) {
	srv := setupTest(t)

	statuses := seatStatuses(t, srv)
	if len(statuses) != 12 {
		t.Errorf("expected 12 seats, got %d", len(statuses))
	}
	if statuses[3] != "sold" || statuses[7] != "sold" {
		t.Errorf("seats 3 and 7 should be pre-sold: %v", statuses)
	}
	if statuses[1] != "available" {
		t.Errorf("seat 1 should be available: %v", statuses[1])
	}
}

func TestSeatMapInvalidTravel(t *testing.T) {
	srv := setupTest(t)

	assertStatus(t, "GET", srv.URL+"/api/travels/999/seats", http.StatusNotFound)
	assertStatus(t, "GET", srv.URL+"/api/travels/abc/seats", http.StatusBadRequest)
}

func TestCreateReservationFlow(t *testing.T) {
	srv := setupTest(t)

	body := assertStatusBody(t, "POST", srv.URL+"/api/reservations",
		map[string]any{"travel_id": 1, "seat_id": 1}, http.StatusCreated)

	res := body["reservation"].(map[string]any)
	if res["status"] != "pending" {
		t.Errorf("expected pending, got %v", res["status"])
	}
	if res["price"].(float64) != 89.90 {
		t.Errorf("expected frozen price 89.90, got %v", res["price"])
	}

	if got := seatStatuses(t, srv); got[1] != "reserved" {
		t.Errorf("seat 1 should be reserved: %v", got[1])
	}
}

func TestCreateReservationConflicts(t *testing.T) {
	srv := setupTest(t)

	assertStatus(t, "POST", srv.URL+"/api/reservations", http.StatusBadRequest) // no body
	assertStatusBody(t, "POST", srv.URL+"/api/reservations", map[string]any{"travel_id": 1},
		http.StatusBadRequest) // missing seat

	// Taken seat.
	assertStatusBody(t, "POST", srv.URL+"/api/reservations",
		map[string]any{"travel_id": 1, "seat_id": 1}, http.StatusCreated)
	assertStatusBody(t, "POST", srv.URL+"/api/reservations",
		map[string]any{"travel_id": 1, "seat_id": 1}, http.StatusConflict)

	// Pre-sold seat (3 and 7 are sold in the seed).
	assertStatusBody(t, "POST", srv.URL+"/api/reservations",
		map[string]any{"travel_id": 1, "seat_id": 3}, http.StatusConflict)

	// Unknown seat.
	assertStatusBody(t, "POST", srv.URL+"/api/reservations",
		map[string]any{"travel_id": 1, "seat_id": 999}, http.StatusNotFound)
	// Unknown travel.
	assertStatusBody(t, "POST", srv.URL+"/api/reservations",
		map[string]any{"travel_id": 999, "seat_id": 1}, http.StatusNotFound)
}

func TestConcurrentReservationsSameSeat(t *testing.T) {
	srv := setupTest(t)

	const attempts = 20
	var wg sync.WaitGroup
	created := make([]int, attempts)

	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			code, _ := doJSON(t, "POST", srv.URL+"/api/reservations",
				map[string]any{"travel_id": 1, "seat_id": 1})
			created[i] = code
		}(i)
	}
	wg.Wait()

	successes := 0
	for _, c := range created {
		if c == http.StatusCreated {
			successes++
		}
	}
	if successes != 1 {
		t.Errorf("expected exactly 1 success, got %d", successes)
	}

	if got := seatStatuses(t, srv); got[1] != "reserved" {
		t.Errorf("seat 1 should be reserved: %v", got[1])
	}
}

func TestPaymentWebhookConfirmsReservation(t *testing.T) {
	srv := setupTest(t)

	_, create := doJSON(t, "POST", srv.URL+"/api/reservations", map[string]any{"travel_id": 1, "seat_id": 1})
	code := reservationCode(t, create)

	webhook := assertStatusBody(t, "POST", srv.URL+"/webhooks/pagamento", map[string]any{
		"event_id": "evt_1", "reserva_id": code, "payment_id": "pay_1", "status": "approved",
	}, http.StatusOK)
	if webhook["result"] != "confirmed" {
		t.Fatalf("expected confirmed, got %v", webhook["result"])
	}

	_, res := doJSON(t, "GET", srv.URL+"/api/reservations/"+code, nil)
	if res["reservation"].(map[string]any)["status"] != "confirmed" {
		t.Errorf("reservation should be confirmed")
	}
	if got := seatStatuses(t, srv); got[1] != "sold" {
		t.Errorf("seat 1 should be sold: %v", got[1])
	}

	// A confirmed reservation can no longer be re-confirmed by a new event.
	webhook2 := assertStatusBody(t, "POST", srv.URL+"/webhooks/pagamento", map[string]any{
		"event_id": "evt_2", "reserva_id": code, "status": "approved",
	}, http.StatusOK)
	if webhook2["result"] != "ignored" {
		t.Errorf("post-confirmation event should be ignored, got %v", webhook2["result"])
	}
}

func TestPaymentWebhookIdempotent(t *testing.T) {
	srv := setupTest(t)

	_, create := doJSON(t, "POST", srv.URL+"/api/reservations", map[string]any{"travel_id": 1, "seat_id": 1})
	code := reservationCode(t, create)

	payload := map[string]any{"event_id": "evt_dup", "reserva_id": code, "status": "approved"}
	assertStatusBody(t, "POST", srv.URL+"/webhooks/pagamento", payload, http.StatusOK)

	// Same event_id again: recorded once, no re-processing.
	dup := assertStatusBody(t, "POST", srv.URL+"/webhooks/pagamento", payload, http.StatusOK)
	if dup["result"] != "already_seen" {
		t.Errorf("expected already_seen, got %v", dup["result"])
	}
}

func TestPaymentWebhookAfterExpiryIgnored(t *testing.T) {
	config.ConfigVars = &config.Config{
		ReservationTTL: 150 * time.Millisecond,
		ExpiryInterval: 30 * time.Millisecond,
	}
	t.Cleanup(func() { config.ConfigVars = nil })

	srv := setupTest(t)

	_, create := doJSON(t, "POST", srv.URL+"/api/reservations", map[string]any{"travel_id": 1, "seat_id": 1})
	code := reservationCode(t, create)

	// Wait for TTL and the expiry sweep to run.
	time.Sleep(400 * time.Millisecond)

	late := assertStatusBody(t, "POST", srv.URL+"/webhooks/pagamento", map[string]any{
		"event_id": "evt_late", "reserva_id": code, "status": "approved",
	}, http.StatusOK)
	if late["result"] != "ignored" {
		t.Errorf("late webhook should be ignored, got %v", late["result"])
	}

	_, res := doJSON(t, "GET", srv.URL+"/api/reservations/"+code, nil)
	if res["reservation"].(map[string]any)["status"] != "expired" {
		t.Errorf("reservation should be expired")
	}

	// Seat released by the sweep: reservable again.
	assertStatusBody(t, "POST", srv.URL+"/api/reservations",
		map[string]any{"travel_id": 1, "seat_id": 1}, http.StatusCreated)
}

func TestReservationNotFound(t *testing.T) {
	srv := setupTest(t)

	assertStatus(t, "GET", srv.URL+"/api/reservations/R-zzzz", http.StatusNotFound)
}

func TestPagesRender(t *testing.T) {
	srv := setupTest(t)

	resp, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("home page should be 200, got %d", resp.StatusCode)
	}

	_, create := doJSON(t, "POST", srv.URL+"/api/reservations", map[string]any{"travel_id": 1, "seat_id": 2})
	code := reservationCode(t, create)

	resp, err = http.Get(srv.URL + "/reserva/" + code)
	if err != nil {
		t.Fatalf("GET /reserva: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("reservation page should be 200, got %d", resp.StatusCode)
	}

	resp, err = http.Get(srv.URL + "/reserva/R-zzzz")
	if err != nil {
		t.Fatalf("GET /reserva missing: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("missing reservation page should be 404, got %d", resp.StatusCode)
	}
}