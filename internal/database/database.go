package database

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"seatreservation/internal/config"
	"seatreservation/internal/models"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var DB *gorm.DB

func Connect() error {
	dsn := config.ConfigVars.DatabaseURL

	if dir := filepath.Dir(dsn); dir != "." {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return fmt.Errorf("failed to create database directory: %w", err)
		}
	}

	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Discard, TranslateError: true})
	if err != nil {
		return fmt.Errorf("failed connecting to database: %w", err)
	}
	configurePragmas(db)

	err = db.AutoMigrate(
		&models.Travel{},
		&models.Seat{},
		&models.Reservation{},
		&models.ReceivedEvent{},
	)
	if err != nil {
		return fmt.Errorf("database auto migration failed: %w", err)
	}

	// Partial unique index: only one active (pending) reservation per seat.
	if err := db.Exec(`
		CREATE UNIQUE INDEX IF NOT EXISTS idx_unique_pending_reservation_per_seat
		ON reservations(seat_id) WHERE status = 'pending'
	`).Error; err != nil {
		return fmt.Errorf("failed to create partial unique index: %w", err)
	}

	DB = db
	return nil
}

// configurePragmas makes SQLite tolerant of concurrent writers: WAL avoids
// reader/writer blocking and busy_timeout makes writers wait instead of
// failing with "database is locked" under contention.
func configurePragmas(db *gorm.DB) {
	db.Exec("PRAGMA journal_mode = WAL")
	db.Exec("PRAGMA busy_timeout = 5000")
}

func Seed() error {
	var count int64
	DB.Model(&models.Travel{}).Count(&count)
	if count > 0 {
		return nil
	}

	loc := time.FixedZone("BRT", -3*60*60)
	travel := models.Travel{
		Code:        "VG-1",
		Origin:      "Curitiba",
		Destination: "Florianópolis",
		DepartureAt: time.Date(2026, 10, 14, 8, 0, 0, 0, loc),
		Price:       89.90,
	}

	err := DB.Create(&travel).Error
	if err != nil {
		return fmt.Errorf("failed to seed travel: %w", err)
	}

	seats := make([]models.Seat, 0, 12)
	for n := 1; n <= 12; n++ {
		status := models.SeatAvailable
		if n == 3 || n == 7 {
			status = models.SeatSold
		}
		seats = append(seats, models.Seat{TravelID: travel.ID, Number: n, Status: status})
	}

	if err := DB.Create(&seats).Error; err != nil {
		return fmt.Errorf("failed to seed seats: %w", err)
	}

	fmt.Printf("[db] seeded travel %s with 12 seats (3 and 7 sold)\n", travel.Code)
	return nil
}