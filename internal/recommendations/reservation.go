package recommendations

import (
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
)

type automaticReservation struct {
	track     domain.Track
	expiresAt time.Time
}

// reserveAutomatic is the last process-local admission gate for automatic
// generators. History remains the durable cooldown after restart. Manual queue
// actions never call this method and therefore keep user control.
func (e *Engine) reserveAutomatic(tracks []domain.Track) []domain.Track {
	if len(tracks) == 0 {
		return tracks
	}
	if e == nil {
		return tracks
	}
	e.reservationMu.Lock()
	defer e.reservationMu.Unlock()
	now := time.Now()
	kept := e.reservations[:0]
	for _, reservation := range e.reservations {
		if now.Before(reservation.expiresAt) {
			kept = append(kept, reservation)
		}
	}
	e.reservations = kept
	result := make([]domain.Track, 0, len(tracks))
	for _, track := range tracks {
		duplicate := false
		for _, reservation := range e.reservations {
			if identity.Equivalent(reservation.track, track) {
				duplicate = true
				break
			}
		}
		if duplicate {
			continue
		}
		result = append(result, track)
		e.reservations = append(e.reservations, automaticReservation{track: track, expiresAt: now.Add(48 * time.Hour)})
	}
	return result
}

func (e *Engine) releaseAutomatic(tracks []domain.Track) {
	if e == nil || len(tracks) == 0 {
		return
	}
	e.reservationMu.Lock()
	defer e.reservationMu.Unlock()
	kept := e.reservations[:0]
	for _, reservation := range e.reservations {
		remove := false
		for _, track := range tracks {
			if identity.Equivalent(reservation.track, track) {
				remove = true
				break
			}
		}
		if !remove {
			kept = append(kept, reservation)
		}
	}
	e.reservations = kept
}
