package investor

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"

	"github.com/arandu-io/hesape/database/model"
)

// PayoutMethod is one way an investor can be paid -- PIX, TED, a crypto
// wallet -- as the admin configured it: its name, whether investors are
// offered it, and the versions of the fields an account of it is made of.
//
// The account itself is arandu-wallet's PayoutAccount, whose Kind is the
// method's Slug and whose Details are the values of the fields. This row is
// the method; PayoutMethodVersion is what an account was declared against.
type PayoutMethod struct {
	model.Model

	ID       string `db:"id"`
	TenantID string `db:"tenant_id"`

	// Slug names the method, once and for good: it is the Kind of every
	// account declared with it. Lowercase letters, digits and dashes.
	Slug string `db:"slug"`

	// Name and Description are what the investor reads when choosing it.
	Name        string `db:"name"`
	Description string `db:"description"`

	// Icon is one of PayoutIcons, what a card of an account of it draws.
	Icon string `db:"icon"`

	// Status is whether investors are offered it.
	Status PayoutMethodStatus `db:"status"`

	// Position orders the methods in a list, the lowest first.
	Position int `db:"position"`

	// CurrentVersion is the number of the latest published version, the one
	// new accounts are declared with; zero while none has been published.
	CurrentVersion int `db:"current_version"`

	CreatedBy string    `db:"created_by"`
	CreatedAt time.Time `db:"created_at"`
	UpdatedAt time.Time `db:"updated_at"`
}

// PayoutMethodStatus is whether a method is offered.
type PayoutMethodStatus string

const (
	// MethodDraft has never been offered: the admin is still writing it.
	MethodDraft PayoutMethodStatus = "draft"
	// MethodActive is offered to the investors, who declare accounts of it.
	MethodActive PayoutMethodStatus = "active"
	// MethodInactive is offered to nobody, and its accounts take no new
	// withdrawal.
	MethodInactive PayoutMethodStatus = "inactive"
)

// PayoutIcons are the icons a method can draw: a closed set, so a card never
// draws a picture somebody uploaded.
var PayoutIcons = []string{"pix", "bank", "crypto", "wallet", "other"}

var payoutMethodTable = model.NewTable(model.TableSpec{
	Name:      payoutMethodsTable,
	New:       func() model.Entity { return new(PayoutMethod) },
	ManualKey: true,
})

// PayoutMethodVersion is one version of a method's fields. A published
// version is never changed: an account keeps the version it was declared
// against, and is read and drawn by it for as long as it exists. The one
// version that is not published is the draft the admin is editing.
type PayoutMethodVersion struct {
	model.Model

	ID       string `db:"id"`
	TenantID string `db:"tenant_id"`
	MethodID string `db:"method_id"`

	// Version counts from one, per method.
	Version int `db:"version"`

	// Status is draft or published.
	Status PayoutVersionStatus `db:"status"`

	// Schema is the version's fields and rules.
	Schema Schema `db:"definition"`

	PublishedBy string     `db:"published_by"`
	PublishedAt *time.Time `db:"published_at"`

	CreatedBy string    `db:"created_by"`
	CreatedAt time.Time `db:"created_at"`
	UpdatedAt time.Time `db:"updated_at"`
}

// PayoutVersionStatus is whether a version can still change.
type PayoutVersionStatus string

const (
	// VersionDraft is being edited, and no account is declared against it.
	VersionDraft PayoutVersionStatus = "draft"
	// VersionPublished is fixed: accounts are declared against it.
	VersionPublished PayoutVersionStatus = "published"
)

var payoutMethodVersionTable = model.NewTable(model.TableSpec{
	Name:      payoutMethodVersionsTable,
	New:       func() model.Entity { return new(PayoutMethodVersion) },
	ManualKey: true,
})

// PayoutAccountLink ties an arandu-wallet payout account to the investor who
// declared it, the method and the version it was declared with, and says
// whether it is the investor's default.
//
// An account is never edited. Replacing one declares a new account and
// marks this link replaced; removing one disables the account in the wallet
// and marks this link removed. The requests that used it keep their
// snapshot of it.
type PayoutAccountLink struct {
	model.Model

	ID         string `db:"id"`
	TenantID   string `db:"tenant_id"`
	InvestorID string `db:"investor_id"`

	// AccountID is the arandu-wallet PayoutAccount.
	AccountID string `db:"account_id"`

	MethodID  string `db:"method_id"`
	VersionID string `db:"version_id"`

	// Default is the account a withdrawal is offered first. One per investor.
	Default Flag `db:"is_default"`

	Status PayoutLinkStatus `db:"status"`

	// ReplacedBy is the link of the account that replaced this one.
	ReplacedBy string `db:"replaced_by"`

	CreatedBy string    `db:"created_by"`
	CreatedAt time.Time `db:"created_at"`
	UpdatedAt time.Time `db:"updated_at"`
}

// PayoutLinkStatus is whether an account takes new withdrawals.
type PayoutLinkStatus string

const (
	// LinkActive takes new withdrawals.
	LinkActive PayoutLinkStatus = "active"
	// LinkReplaced was replaced by another account of the same method.
	LinkReplaced PayoutLinkStatus = "replaced"
	// LinkRemoved was removed by the investor.
	LinkRemoved PayoutLinkStatus = "removed"
)

var payoutAccountLinkTable = model.NewTable(model.TableSpec{
	Name:      payoutAccountLinksTable,
	New:       func() model.Entity { return new(PayoutAccountLink) },
	ManualKey: true,
})

// The tables of the payout methods.
const (
	payoutMethodsTable        = "investor_payout_methods"
	payoutMethodVersionsTable = "investor_payout_method_versions"
	payoutAccountLinksTable   = "investor_payout_account_links"
)

// IsOffered reports whether investors may declare accounts of the method.
func (m PayoutMethod) IsOffered() bool { return m.Status == MethodActive && m.CurrentVersion > 0 }

// Activate offers the method to the investors. A method with no published
// version has nothing to offer.
func (m *PayoutMethod) Activate(now time.Time) error {
	if m.CurrentVersion == 0 {
		return fmt.Errorf("investor: payout method %s has no published version", m.Slug)
	}
	m.Status = MethodActive
	m.UpdatedAt = now.UTC()
	return nil
}

// Deactivate stops offering the method.
func (m *PayoutMethod) Deactivate(now time.Time) {
	m.Status = MethodInactive
	m.UpdatedAt = now.UTC()
}

// IsPublished reports whether the version is fixed.
func (v PayoutMethodVersion) IsPublished() bool { return v.Status == VersionPublished }

// Publish fixes the draft as the version accounts are declared against.
func (v *PayoutMethodVersion) Publish(by string, now time.Time) error {
	if v.Status != VersionDraft {
		return fmt.Errorf("investor: version %d is already published", v.Version)
	}
	at := now.UTC()
	v.Status, v.PublishedBy, v.PublishedAt, v.UpdatedAt = VersionPublished, by, &at, at
	return nil
}

// IsActive reports whether the account takes new withdrawals.
func (l PayoutAccountLink) IsActive() bool { return l.Status == LinkActive }

// Schema is a version's fields, in the order a form asks for them, and the
// rules the version keeps about the account and its payment.
type Schema struct {
	Fields []Field `json:"fields"`
	// HolderMustMatch says the account has to be in the investor's own name
	// and document: the form says so, and the operator checks it.
	HolderMustMatch bool `json:"holder_must_match"`
	// Proof is the key of the ProofPattern a payment's identifier is checked
	// against: "pix_e2e", "ted", "crypto_tx" or "any".
	Proof string `json:"proof"`
	// Label is how an account's label is written from its values.
	Label LabelSpec `json:"label"`
}

// LabelSpec writes an account's label: the prefix, then the values of the
// fields named, joined by " · ".
type LabelSpec struct {
	Prefix string   `json:"prefix,omitempty"`
	Fields []string `json:"fields,omitempty"`
}

// Field is one field of a schema.
type Field struct {
	// Key names the value in the account's details: lowercase snake_case,
	// fixed once published.
	Key string `json:"key"`
	// Type is one of the field types FieldTypes lists.
	Type        string `json:"type"`
	Label       string `json:"label"`
	Help        string `json:"help,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
	Required    bool   `json:"required,omitempty"`
	// Options are what a select or a radio offers, up to MaxFieldOptions.
	Options []FieldOption `json:"options,omitempty"`
	// Group puts consecutive fields with the same name under one heading.
	Group string `json:"group,omitempty"`
	// VisibleWhen asks for the field only when an earlier select or radio
	// holds one of the values given.
	VisibleWhen *VisibleWhen `json:"visible_when,omitempty"`
	// Validator carries the type's parameters: lengths, bounds, a pattern, a
	// sibling field.
	Validator Validator `json:"validator,omitempty"`
	// MaskedInLists draws the value masked wherever accounts are listed.
	MaskedInLists bool `json:"masked_in_lists,omitempty"`
	// Copyable offers the operator a button that copies the value.
	Copyable bool `json:"copyable,omitempty"`
}

// FieldOption is one choice of a select or a radio.
type FieldOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// VisibleWhen names an earlier select or radio and the values that show the
// field.
type VisibleWhen struct {
	Field string   `json:"field"`
	In    []string `json:"in"`
}

// Validator is the typed parameters of a field's type. Which ones a type
// reads is the type's: a text reads the lengths, a number the bounds, a
// pattern the expression, a PIX key the field holding its kind.
type Validator struct {
	MinLength int    `json:"min_length,omitempty"`
	MaxLength int    `json:"max_length,omitempty"`
	Min       *int64 `json:"min,omitempty"`
	Max       *int64 `json:"max,omitempty"`
	Pattern   string `json:"pattern,omitempty"`
	// Sibling is the key of the earlier field the value is read with: the
	// kind of a PIX key.
	Sibling string `json:"sibling,omitempty"`
}

// Value writes the schema as the JSON the column holds.
func (s Schema) Value() (driver.Value, error) {
	body, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	return string(body), nil
}

// Scan reads the schema back.
func (s *Schema) Scan(value any) error {
	var body []byte
	switch v := value.(type) {
	case nil:
		*s = Schema{}
		return nil
	case string:
		body = []byte(v)
	case []byte:
		body = v
	default:
		return fmt.Errorf("investor: cannot read %T as a schema", value)
	}
	if len(body) == 0 {
		*s = Schema{}
		return nil
	}
	var out Schema
	if err := json.Unmarshal(body, &out); err != nil {
		return fmt.Errorf("investor: the schema column does not hold a schema: %w", err)
	}
	*s = out
	return nil
}

// Field answers the field with the key, and whether there is one.
func (s Schema) Field(key string) (Field, bool) {
	for _, f := range s.Fields {
		if f.Key == key {
			return f, true
		}
	}
	return Field{}, false
}

// index is where the field with the key sits, or -1.
func (s Schema) index(key string) int {
	for i, f := range s.Fields {
		if f.Key == key {
			return i
		}
	}
	return -1
}

// clone is a copy that shares nothing with s.
func (s Schema) clone() Schema {
	body, _ := json.Marshal(s)
	var out Schema
	_ = json.Unmarshal(body, &out)
	if out.Fields == nil {
		out.Fields = []Field{}
	}
	return out
}
