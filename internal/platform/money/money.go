// Package money: XAF has no minor unit, so amounts are whole francs in an int64. Never float.
package money

import (
	"strconv"
	"strings"
)

type XAF int64

func (m XAF) Add(o XAF) XAF    { return m + o }
func (m XAF) Sub(o XAF) XAF    { return m - o }
func (m XAF) IsZero() bool     { return m == 0 }
func (m XAF) IsNegative() bool { return m < 0 }

// String formats with a thin space thousands separator: "150 000 XAF".
func (m XAF) String() string {
	s := strconv.FormatInt(int64(m), 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteRune(' ')
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String() + " XAF"
	}
	return b.String() + " XAF"
}
