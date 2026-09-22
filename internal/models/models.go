package models

import "time"

type Travel struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	Code        string    `gorm:"uniqueIndex; not null" json:"code"`
	Origin      string    `gorm:"not null" json:"origin"`
	Destination string    `gorm:"not null" json:"destination"`
	DepartureAt time.Time `gorm:"not null" json:"departure_at"`
	Price       float64   `gorm:"not null" json:"price"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type SeatStatus string

const (
	SeatAvailable SeatStatus = "available"
	SeatReserved  SeatStatus = "reserved"
	SeatSold      SeatStatus = "sold"
)

type Seat struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	TravelID  uint       `gorm:"not null; uniqueIndex:idx_seat_travel_number" json:"travel_id"`
	Number    int        `gorm:"not null; uniqueIndex:idx_seat_travel_number" json:"number"`
	Status    SeatStatus `gorm:"not null; default:available; index" json:"status"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

type ReservationStatus string

const (
	ReservationPending   ReservationStatus = "pending"
	ReservationConfirmed ReservationStatus = "confirmed"
	ReservationExpired   ReservationStatus = "expired"
)

type Reservation struct {
	ID         uint              `gorm:"primaryKey" json:"id"`
	Code       string            `gorm:"uniqueIndex; not null" json:"code"`
	TravelID   uint              `gorm:"not null; index" json:"travel_id"`
	SeatID     uint              `gorm:"not null; index" json:"seat_id"`
	Price      float64           `gorm:"not null" json:"price"`
	Status     ReservationStatus `gorm:"not null; default:pending; index" json:"status"`
	ExpiresAt  time.Time         `gorm:"not null; index" json:"expires_at"`
	ConfirmedAt *time.Time       `json:"confirmed_at,omitempty"`
	CreatedAt  time.Time         `json:"created_at"`
	UpdatedAt  time.Time         `json:"updated_at"`
	Travel     *Travel           `gorm:"foreignKey:TravelID" json:"travel,omitempty"`
	Seat       *Seat             `gorm:"foreignKey:SeatID" json:"seat,omitempty"`
}

// ReceivedEvent persists webhook event IDs so duplicate callbacks are ignored.
type ReceivedEvent struct {
	ID       uint      `gorm:"primaryKey" json:"id"`
	EventID  string    `gorm:"uniqueIndex; not null" json:"event_id"`
	ReservationCode string `gorm:"not null; index" json:"reservation_code"`
	Status   string    `gorm:"not null" json:"status"`
	PaymentID string   `json:"payment_id"`
	ReceivedAt time.Time `json:"received_at"`
}