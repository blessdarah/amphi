package components

import (
	"strconv"

	"github.com/a-h/templ"
)

// BulkValue is a row's tick-box value: its id and version (BulkCheck).
func BulkValue(id string, version int) string { return id + ":" + strconv.Itoa(version) }

// BulkBarOf is the TableCard's Bulk slot: nil (no bar, no tick boxes) when p is nil.
func BulkBarOf(p *BulkProps) templ.Component {
	if p == nil {
		return nil
	}
	return BulkBar(*p)
}
