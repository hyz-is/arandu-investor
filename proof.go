package investor

import (
	"regexp"
	"strings"
)

// ProofPattern is how the identifier of a payment made by one method is
// written: the end-to-end identifier of a PIX, the control number of a TED,
// the hash of a crypto transaction. A version of a method names one by its
// key, and no withdrawal of that method is marked paid with an identifier
// that does not match it.
type ProofPattern struct {
	// Key is what a schema names: "pix_e2e".
	Key string
	re  *regexp.Regexp
	// fold says how the identifier is stored: upper or lower case, or as
	// typed.
	fold func(string) string
}

// proofPatterns is the closed set.
var proofPatterns = []ProofPattern{
	// E, the payer's ISPB, the date and time to the minute, and eleven
	// letters or digits: the Banco Central's end-to-end identifier.
	{Key: "pix_e2e", re: regexp.MustCompile(`^E[0-9]{8}[0-9]{12}[0-9A-Z]{11}$`), fold: strings.ToUpper},
	// The control number a bank gives a TED, as its receipt prints it.
	{Key: "ted", re: regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z./-]{3,63}$`)},
	// A transaction hash: 64 hexadecimal digits, with 0x on the networks
	// that write one. Stored lowercase, as it is written in the explorers.
	{Key: "crypto_tx", re: regexp.MustCompile(`^(0x)?[0-9a-f]{64}$`), fold: strings.ToLower},
	// Any identifier of four to sixty-four printable characters, for a
	// method whose payments carry no standard one.
	{Key: "any", re: regexp.MustCompile(`^[[:graph:]]{4,64}$`)},
}

// ProofPatterns are the keys of the payment identifiers a method can name.
func ProofPatterns() []string {
	out := make([]string, 0, len(proofPatterns))
	for _, p := range proofPatterns {
		out = append(out, p.Key)
	}
	return out
}

// ProofPatternOf answers the pattern with the key, and whether there is one.
func ProofPatternOf(key string) (ProofPattern, bool) {
	for _, p := range proofPatterns {
		if p.Key == key {
			return p, true
		}
	}
	return ProofPattern{}, false
}

// Normalize answers the identifier as it is stored, and whether it matches.
func (p ProofPattern) Normalize(id string) (string, bool) {
	id = strings.TrimSpace(id)
	if p.fold != nil {
		id = p.fold(id)
	}
	return id, p.re != nil && p.re.MatchString(id)
}
