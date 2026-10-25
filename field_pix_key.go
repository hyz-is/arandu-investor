package investor

import (
	"regexp"
	"strings"

	"github.com/arandu-io/framework/validation"
	br "github.com/hyz-is/arandu-br"
)

// randomKeyPattern is a PIX random key: a UUID, as the bank shows it.
var randomKeyPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// pixKeyField is a PIX key, checked as the kind of key the sibling field
// holds: a CPF or a CNPJ by arandu-br's check digits, an e-mail as the
// framework reads one, a mobile number by arandu-br, or a random key. It is
// a composition of those checks, and nothing more of PIX is known here.
type pixKeyField struct{ baseField }

func (pixKeyField) Name() string  { return "pix_key" }
func (pixKeyField) Input() string { return InputText }

// Check requires the sibling: an earlier select or radio whose values are
// kinds of PIX key.
func (pixKeyField) Check(f Field, before []Field) []string {
	sibling, ok := earlierChoice(before, f.Validator.Sibling)
	if !ok || len(sibling.Options) == 0 {
		return []string{message("sibling")}
	}
	for _, o := range sibling.Options {
		if !isPixKeyType(o.Value) {
			return []string{message("sibling")}
		}
	}
	return nil
}

// Normalize checks the key against its kind, and stores it as the bank
// reads it: digits for a document, the number with +55 for a phone,
// lowercase for an e-mail and a random key.
func (pixKeyField) Normalize(f Field, value string, values map[string]string) (string, string) {
	value = strings.TrimSpace(value)
	switch values[f.Validator.Sibling] {
	case "cpf":
		if digits, err := br.ParseCPF(value); err == nil {
			return digits, ""
		}
	case "cnpj":
		if stored, err := br.ParseCNPJ(value); err == nil {
			return stored, ""
		}
	case "email":
		lower := strings.ToLower(value)
		e := validation.Errors{}
		validation.Email(e, probedValue, lower)
		if !e.Any() && len(lower) <= 77 {
			return lower, ""
		}
	case "phone":
		digits := digitsOf(value)
		if len(digits) == 13 && strings.HasPrefix(digits, "55") {
			digits = digits[2:]
		}
		if mobile, err := br.ParseMobile(digits); err == nil {
			return "+55" + mobile, ""
		}
	case "random", "evp":
		if lower := strings.ToLower(value); randomKeyPattern.MatchString(lower) {
			return lower, ""
		}
	}
	return value, message("pix_key_invalid")
}

// Display formats a document key; the others read as stored.
func (pixKeyField) Display(_ Field, value string) string {
	switch {
	case len(value) == 11 && digitsOf(value) == value:
		return br.CPF(value)
	case len(value) == 14 && !strings.Contains(value, "@") && !strings.HasPrefix(value, "+"):
		return br.CNPJ(value)
	}
	return value
}

// Mask hides most of the key.
func (pixKeyField) Mask(_ Field, value string) string {
	switch {
	case strings.Contains(value, "@"):
		return maskEmail(value)
	case len(value) == 11 && digitsOf(value) == value:
		return br.RedactCPF(value, br.KeepCPFMiddle)
	}
	return maskTail(value, 4)
}

// pixKeyTypes are the kinds of PIX key the bank knows.
var pixKeyTypes = map[string]bool{"cpf": true, "cnpj": true, "email": true, "phone": true, "random": true, "evp": true}

func isPixKeyType(v string) bool { return pixKeyTypes[v] }
