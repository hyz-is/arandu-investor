package investor

import (
	"strings"

	br "github.com/hyz-is/arandu-br"
)

// dateField is a calendar day, stored as YYYY-MM-DD.
type dateField struct{ baseField }

func (dateField) Name() string  { return "date" }
func (dateField) Input() string { return InputDate }

// Normalize reads the day.
func (dateField) Normalize(_ Field, value string, _ map[string]string) (string, string) {
	value = strings.TrimSpace(value)
	d, err := ParseDay(value)
	if err != nil || d.IsZero() {
		return value, message("day", dayLayout)
	}
	return string(d), ""
}

// Display is the day as Brazilians write it.
func (dateField) Display(_ Field, value string) string {
	d, err := ParseDay(value)
	if err != nil || d.IsZero() {
		return value
	}
	return br.Date(d.Time())
}

// Mask hides the day and the month.
func (dateField) Mask(_ Field, value string) string {
	if len(value) == len(DayLayout) {
		return "••/••/" + value[:4]
	}
	return maskTail(value, 2)
}
