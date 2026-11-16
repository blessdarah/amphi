// Package clock is the time port. Services take a Clock; tests use Fixed.
package clock

import "time"

type Clock interface{ Now() time.Time }

type System struct{}

func (System) Now() time.Time { return time.Now().UTC() }

type Fixed struct{ T time.Time }

func (f Fixed) Now() time.Time { return f.T }

// Douala is the display time zone (convention: store UTC, display Africa/Douala).
var Douala = mustLoad("Africa/Douala")

func mustLoad(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.FixedZone("WAT", 3600)
	}
	return loc
}
