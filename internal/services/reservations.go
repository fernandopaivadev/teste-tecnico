package services

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"seatreservation/internal/config"
	"seatreservation/internal/database"
	"seatreservation/internal/models"
)

// reservationTTL returns how long a pending reservation holds a seat.
func reservationTTL() time.Duration {
	if config.ConfigVars != nil && config.ConfigVars.ReservationTTL > 0 {
		return config.ConfigVars.ReservationTTL
	}
	return 10 * time.Minute
}

var (
	ErrTravelNotFound      = errors.New("travel not found")
	ErrSeatNotFound        = errors.New("seat not found")
	ErrSeatUnavailable     = errors.New("seat already taken")
	ErrReservationNotFound = errors.New("reservation not found")
)

// SeatAvailability is the public seat map representation.
type SeatAvailability struct {
	ID     uint   `json:"id"`
	Number int    `json:"number"`
	Status string `json:"status"`
}

type ReservationView struct {
	Code       string                   `json:"code"`
	Status     models.ReservationStatus `json:"status"`
	Price      float64                  `json:"price"`
	SeatNumber int                      `json:"seat_number"`
	ExpiresAt  time.Time                `json:"expires_at"`
	TravelCode string                   `json:"travel_code"`
}

// GetReservation loads a reservation by code with its seat and travel details.
func GetReservation(code string) (*ReservationView, error) {
	var res models.Reservation
	if err := database.DB.Preload("Seat").Preload("Travel").Where("code = ?", code).First(&res).Error; err != nil {
		return nil, ErrReservationNotFound
	}
	return reservationView(&res), nil
}

func reservationView(res *models.Reservation) *ReservationView {
	view := &ReservationView{
		Code:      res.Code,
		Status:    res.Status,
		Price:     res.Price,
		ExpiresAt: res.ExpiresAt,
	}
	if res.Seat != nil {
		view.SeatNumber = res.Seat.Number
	}
	if res.Travel != nil {
		view.TravelCode = res.Travel.Code
	}
	return view
}

// SeatMap returns the current availability of every seat in a travel.
func SeatMap(travelID uint) ([]SeatAvailability, error) {
	var seats []models.Seat
	if err := database.DB.Where("travel_id = ?", travelID).Order("number").Find(&seats).Error; err != nil {
		return nil, err
	}

	out := make([]SeatAvailability, 0, len(seats))
	for _, s := range seats {
		out = append(out, SeatAvailability{ID: s.ID, Number: s.Number, Status: string(s.Status)})
	}
	return out, nil
}

// CreateReservation reserves a seat atomically: the seat is claimed inside the
// same transaction the reservation is written, so two concurrent requests
// cannot both reserve the same seat.
func CreateReservation(travelID, seatID uint) (*ReservationView, error) {
	res := &models.Reservation{}
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		var travel models.Travel
		if err := tx.First(&travel, travelID).Error; err != nil {
			return ErrTravelNotFound
		}

		// Check the seat exists (and belongs to this travel) so the caller
		// gets a 404 instead of a misleading "unavailable".
		var seat models.Seat
		if err := tx.First(&seat, seatID).Error; err != nil {
			return ErrSeatNotFound
		}
		if seat.TravelID != travelID {
			return ErrSeatNotFound
		}

		// Claim the seat first via conditional UPDATE — this is the single
		// point of truth.  Only one transaction can flip available→reserved.
		result := tx.Model(&models.Seat{}).
			Where("id = ? AND travel_id = ? AND status = ?", seatID, travelID, models.SeatAvailable).
			Update("status", models.SeatReserved)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrSeatUnavailable
		}

		code, err := newReservationCode()
		if err != nil {
			return err
		}

		res = &models.Reservation{
			Code:      code,
			TravelID:  travelID,
			SeatID:    seatID,
			Price:     travel.Price,
			Status:    models.ReservationPending,
			ExpiresAt: time.Now().Add(reservationTTL()),
		}
		return tx.Create(res).Error
	})

	if err != nil {
		return nil, err
	}
	return GetReservation(res.Code)
}

// ExpireReservations flips overdue pending reservations to expired and frees
// their seats. Safe to call concurrently and repeatedly.
func ExpireReservations() {
	var overdue []models.Reservation
	database.DB.Where("status = ? AND expires_at < ?", models.ReservationPending, time.Now()).
		Select("id", "seat_id").Find(&overdue)

	for _, r := range overdue {
		database.DB.Transaction(func(tx *gorm.DB) error {
			tx.Model(&models.Reservation{}).
				Where("id = ? AND status = ?", r.ID, models.ReservationPending).
				Update("status", models.ReservationExpired)
			tx.Model(&models.Seat{}).
				Where("id = ? AND status = ?", r.SeatID, models.SeatReserved).
				Update("status", models.SeatAvailable)
			return nil
		})
	}
}

// PaymentEvent is the payload received from the external gateway webhook.
type PaymentEvent struct {
	EventID         string `json:"event_id"`
	ReservationCode string `json:"reserva_id"`
	PaymentID       string `json:"payment_id"`
	Status          string `json:"status"`
}

// PaymentOutcome describes what the webhook did with the payment event.
type PaymentOutcome string

const (
	PaymentConfirmed   PaymentOutcome = "confirmed"    // reservation promoted to confirmed
	PaymentIgnored     PaymentOutcome = "ignored"      // duplicate, unknown status, or after expiry
	PaymentAlreadySeen PaymentOutcome = "already_seen" // duplicate event id
)

// ProcessPaymentEvent handles a payment webhook call. It is idempotent on
// event_id, tolerates out-of-order/duplicate delivery, and never confirms a
// reservation that already expired.
func ProcessPaymentEvent(ev models.ReceivedEvent, outcome *PaymentOutcome) error {
	return database.DB.Transaction(func(tx *gorm.DB) error {
		var seen models.ReceivedEvent
		err := tx.Where("event_id = ?", ev.EventID).First(&seen).Error
		if err == nil {
			*outcome = PaymentAlreadySeen
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		// Records the event as received even when it does nothing, so retries
		// of the same event never confirm twice.
		if err := tx.Create(&ev).Error; err != nil {
			return err
		}

		if ev.Status != "approved" {
			*outcome = PaymentIgnored
			return nil
		}

		var res models.Reservation
		if err := tx.Where("code = ?", ev.ReservationCode).First(&res).Error; err != nil {
			*outcome = PaymentIgnored // unknown reservation; nothing to promote
			return nil
		}
		if res.Status == models.ReservationConfirmed ||
			res.Status != models.ReservationPending ||
			time.Now().After(res.ExpiresAt) {
			*outcome = PaymentIgnored
			return nil
		}

		now := time.Now()
		if err := tx.Model(&res).Updates(map[string]any{
			"status":       models.ReservationConfirmed,
			"confirmed_at": now,
		}).Error; err != nil {
			return err
		}
		if err := tx.Model(&models.Seat{}).Where("id = ?", res.SeatID).Update("status", models.SeatSold).Error; err != nil {
			return err
		}
		*outcome = PaymentConfirmed
		return nil
	})
}

func newReservationCode() (string, error) {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("failed to generate reservation code: %w", err)
	}
	return "R-" + hex.EncodeToString(b), nil
}
