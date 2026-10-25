package investor

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/arandu-io/framework/data"
	"github.com/arandu-io/framework/security"
	"github.com/arandu-io/framework/validation"
	"github.com/arandu-io/hesape/database"
)

// The admin's side of the payout methods: the list, the builder that edits a
// method's draft field by field, the preview of what publishing would change,
// and offering and withdrawing a method. Every method asks the policy first,
// like every other.

// PayoutMethodView is a method as the screens read it: its versions, its
// draft, and how many accounts are declared with it.
type PayoutMethodView struct {
	Method *PayoutMethod
	// Current is the version new accounts are declared with, nil while none
	// is published; Draft is the version being edited, nil when none is.
	Current, Draft *PayoutMethodVersion
	// Versions are every published version, the newest first.
	Versions []*PayoutMethodVersion
	// Accounts is how many accounts that still take withdrawals were
	// declared with the method, and Investors how many investors hold them.
	Accounts, Investors int
}

// PayoutMethodRequest is what the admin writes about a method itself. The
// slug is read on creation only: it is the Kind of every account of the
// method, and an account's kind does not change.
type PayoutMethodRequest struct {
	Slug        string
	Name        string
	Description string
	Icon        string
	Position    int
}

// Validate reports the errors per field. creating says whether the slug is
// read.
func (r PayoutMethodRequest) validate(creating bool) validation.Errors {
	e := validation.Errors{}
	if creating && !methodSlugPattern.MatchString(strings.TrimSpace(r.Slug)) {
		e.Add("slug", message("method_slug"))
	}
	validation.Required(e, "name", strings.TrimSpace(r.Name))
	validation.MaxLen(e, "name", r.Name, maxNameLen)
	validation.MaxLen(e, "description", r.Description, maxTextLen)
	if !slices.Contains(PayoutIcons, r.Icon) {
		e.Add("icon", message("one_of", map[string]any{"options": strings.Join(PayoutIcons, ", ")}))
	}
	if r.Position < 0 || r.Position > 1000 {
		e.Add("position", message("position"))
	}
	return e
}

// PayoutRules are the rules of a draft beyond its fields.
type PayoutRules struct {
	HolderMustMatch bool
	Proof           string
	LabelPrefix     string
	LabelFields     []string
}

// ensureMethods writes the seeded methods for a tenant that has none -- one
// that had no investor when the migration ran -- in the language of the
// request. The unique slug keeps two first requests from writing them twice.
func (s *InvestorService) ensureMethods(ctx context.Context, g security.Grant, actor security.Subject) error {
	n, err := PayoutMethods(s.db).Count(ctx, g)
	if err != nil || n > 0 {
		return err
	}
	now := s.now()
	for i, seed := range seededMethods(s.labelsFor(ctx)) {
		err := database.Transaction(ctx, s.db, func(ctx context.Context) error {
			method, err := PayoutMethods(s.db).New()
			if err != nil {
				return err
			}
			if method.ID, err = data.NewID(); err != nil {
				return err
			}
			method.TenantID = data.Tenant(g)
			method.Slug, method.Name, method.Description, method.Icon = seed.slug, seed.name, seed.description, seed.icon
			method.Status, method.Position = seed.status, i+1
			method.CreatedBy = actor.ID
			method.CreatedAt, method.UpdatedAt = now, now
			version, err := PayoutMethodVersions(s.db).New()
			if err != nil {
				return err
			}
			if version.ID, err = data.NewID(); err != nil {
				return err
			}
			version.TenantID = data.Tenant(g)
			version.MethodID, version.Version, version.Status = method.ID, 1, VersionDraft
			version.Schema = seed.schema.clone()
			version.CreatedBy = actor.ID
			version.CreatedAt, version.UpdatedAt = now, now
			if seed.status != MethodDraft {
				if err := version.Publish(actor.ID, now); err != nil {
					return err
				}
				method.CurrentVersion = 1
			}
			if _, err := method.Save(ctx, g); err != nil {
				return err
			}
			_, err = version.Save(ctx, g)
			return err
		})
		if err != nil && !errors.Is(err, database.ErrUniqueViolation) {
			return err
		}
	}
	return nil
}

// PayoutMethods lists the payout methods, by position: every one for the
// admin, with its accounts counted; for an investor, the ones offered and the
// ones of their own accounts.
func (s *InvestorService) PayoutMethods(ctx context.Context, actor security.Subject) ([]PayoutMethodView, error) {
	g, err := security.Authorize(ctx, s.policy, actor, PayoutMethodsView, Investor{})
	if err != nil {
		return nil, err
	}
	if err := s.ensureMethods(ctx, g, actor); err != nil {
		return nil, err
	}
	methods, err := PayoutMethods(s.db).OrderBy("position").OrderBy("name").OrderBy("id").Get(ctx, g)
	if err != nil {
		return nil, err
	}
	if IsAdmin(actor) {
		return s.methodViews(ctx, g, methods, true)
	}
	me, err := Investors(s.db).Where("user_id", "=", actor.ID).First(ctx, g)
	if err != nil {
		return nil, err
	}
	if me == nil {
		return nil, ErrNotFound
	}
	if _, err := security.Authorize(ctx, s.policy, actor, PayoutMethodsView, *me); err != nil {
		return nil, err
	}
	links, err := PayoutAccountLinks(s.db).Where("investor_id", "=", me.ID).Get(ctx, g)
	if err != nil {
		return nil, err
	}
	mine := map[string]bool{}
	for _, l := range links {
		mine[l.MethodID] = true
	}
	shown := methods[:0]
	for _, m := range methods {
		if m.IsOffered() || mine[m.ID] {
			shown = append(shown, m)
		}
	}
	return s.methodViews(ctx, g, shown, false)
}

// methodViews reads the versions of the methods, and their accounts when
// counted is true.
func (s *InvestorService) methodViews(ctx context.Context, g security.Grant, methods []*PayoutMethod, counted bool) ([]PayoutMethodView, error) {
	out := make([]PayoutMethodView, 0, len(methods))
	for _, m := range methods {
		v, err := s.methodView(ctx, g, m, counted)
		if err != nil {
			return nil, err
		}
		out = append(out, *v)
	}
	return out, nil
}

// methodView reads one method's versions and, when counted, its accounts.
func (s *InvestorService) methodView(ctx context.Context, g security.Grant, m *PayoutMethod, counted bool) (*PayoutMethodView, error) {
	versions, err := PayoutMethodVersions(s.db).Where("method_id", "=", m.ID).OrderByDesc("version").Get(ctx, g)
	if err != nil {
		return nil, err
	}
	view := &PayoutMethodView{Method: m}
	for _, v := range versions {
		switch {
		case !v.IsPublished():
			view.Draft = v
		default:
			view.Versions = append(view.Versions, v)
			if v.Version == m.CurrentVersion {
				view.Current = v
			}
		}
	}
	if counted {
		links, err := PayoutAccountLinks(s.db).Where("method_id", "=", m.ID).Where("status", "=", string(LinkActive)).Get(ctx, g)
		if err != nil {
			return nil, err
		}
		holders := map[string]bool{}
		for _, l := range links {
			holders[l.InvestorID] = true
		}
		view.Accounts, view.Investors = len(links), len(holders)
	}
	return view, nil
}

// PayoutMethod answers one method for the admin's builder.
func (s *InvestorService) PayoutMethod(ctx context.Context, actor security.Subject, id string) (*PayoutMethodView, error) {
	g, err := security.Authorize(ctx, s.policy, actor, PayoutMethodsManage, Investor{})
	if err != nil {
		return nil, err
	}
	m, err := PayoutMethods(s.db).WhereKey(id).First(ctx, g)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, ErrNotFound
	}
	return s.methodView(ctx, g, m, true)
}

// CreatePayoutMethod registers a method as a draft, with an empty first
// version for the builder to fill.
func (s *InvestorService) CreatePayoutMethod(ctx context.Context, actor security.Subject, in PayoutMethodRequest) (*PayoutMethod, error) {
	if errs := in.validate(true); errs.Any() {
		return nil, errs
	}
	g, err := security.Authorize(ctx, s.policy, actor, PayoutMethodsManage, Investor{})
	if err != nil {
		return nil, err
	}
	if err := s.ensureMethods(ctx, g, actor); err != nil {
		return nil, err
	}
	slug := strings.TrimSpace(in.Slug)
	if taken, err := PayoutMethods(s.db).Where("slug", "=", slug).First(ctx, g); err != nil || taken != nil {
		if err != nil {
			return nil, err
		}
		return nil, validation.Errors{"slug": {message("method_slug_taken")}}
	}
	now := s.now()
	method, err := PayoutMethods(s.db).New()
	if err != nil {
		return nil, err
	}
	if method.ID, err = data.NewID(); err != nil {
		return nil, err
	}
	method.TenantID = data.Tenant(g)
	method.Slug = slug
	method.Name, method.Description, method.Icon = strings.TrimSpace(in.Name), strings.TrimSpace(in.Description), in.Icon
	method.Status, method.Position = MethodDraft, in.Position
	method.CreatedBy = actor.ID
	method.CreatedAt, method.UpdatedAt = now, now
	draft, err := PayoutMethodVersions(s.db).New()
	if err != nil {
		return nil, err
	}
	if draft.ID, err = data.NewID(); err != nil {
		return nil, err
	}
	draft.TenantID = data.Tenant(g)
	draft.MethodID, draft.Version, draft.Status = method.ID, 1, VersionDraft
	draft.Schema = Schema{Fields: []Field{}, Proof: "any", HolderMustMatch: true}
	draft.CreatedBy = actor.ID
	draft.CreatedAt, draft.UpdatedAt = now, now
	err = database.Transaction(ctx, s.db, func(ctx context.Context) error {
		if _, err := method.Save(ctx, g); err != nil {
			return err
		}
		_, err := draft.Save(ctx, g)
		return err
	})
	if errors.Is(err, database.ErrUniqueViolation) {
		return nil, validation.Errors{"slug": {message("method_slug_taken")}}
	}
	if err != nil {
		return nil, err
	}
	if err := s.record(ctx, g, actor, EventPayoutMethodCreated, "investor_payout_method", method.ID, map[string]any{"slug": method.Slug, "name": method.Name}); err != nil {
		return nil, err
	}
	return method, nil
}

// UpdatePayoutMethod changes what a method says about itself: its name, its
// description, its icon and its place in the list. The slug stays.
func (s *InvestorService) UpdatePayoutMethod(ctx context.Context, actor security.Subject, id string, in PayoutMethodRequest) (*PayoutMethod, error) {
	if errs := in.validate(false); errs.Any() {
		return nil, errs
	}
	g, err := security.Authorize(ctx, s.policy, actor, PayoutMethodsManage, Investor{})
	if err != nil {
		return nil, err
	}
	m, err := PayoutMethods(s.db).WhereKey(id).First(ctx, g)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, ErrNotFound
	}
	m.Name, m.Description, m.Icon, m.Position = strings.TrimSpace(in.Name), strings.TrimSpace(in.Description), in.Icon, in.Position
	m.UpdatedAt = s.now()
	if _, err := m.Save(ctx, g); err != nil {
		return nil, err
	}
	if err := s.record(ctx, g, actor, EventPayoutMethodUpdated, "investor_payout_method", m.ID, map[string]any{"name": m.Name, "icon": m.Icon}); err != nil {
		return nil, err
	}
	return m, nil
}

// draftOf answers the method's draft, starting one from the version in force
// when there is none: what the builder edits is always a copy, never a
// published version.
func (s *InvestorService) draftOf(ctx context.Context, g security.Grant, actor security.Subject, m *PayoutMethod) (*PayoutMethodVersion, error) {
	versions, err := PayoutMethodVersions(s.db).Where("method_id", "=", m.ID).OrderByDesc("version").Get(ctx, g)
	if err != nil {
		return nil, err
	}
	next := 1
	base := Schema{Fields: []Field{}, Proof: "any", HolderMustMatch: true}
	for _, v := range versions {
		if !v.IsPublished() {
			return v, nil
		}
		if v.Version >= next {
			next = v.Version + 1
		}
		if v.Version == m.CurrentVersion {
			base = v.Schema.clone()
		}
	}
	now := s.now()
	draft, err := PayoutMethodVersions(s.db).New()
	if err != nil {
		return nil, err
	}
	if draft.ID, err = data.NewID(); err != nil {
		return nil, err
	}
	draft.TenantID = data.Tenant(g)
	draft.MethodID, draft.Version, draft.Status, draft.Schema = m.ID, next, VersionDraft, base
	draft.CreatedBy = actor.ID
	draft.CreatedAt, draft.UpdatedAt = now, now
	if _, err := draft.Save(ctx, g); err != nil {
		return nil, err
	}
	return draft, nil
}

// editDraft loads the method the query names and its draft, applies the
// edit, and saves the draft, after the caller authorized. An edit that
// refuses leaves the draft as it was.
func (s *InvestorService) editDraft(ctx context.Context, g security.Grant, actor security.Subject, q *PayoutMethodQuery, edit func(*Schema) error) (*PayoutMethodVersion, error) {
	m, err := q.First(ctx, g)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, ErrNotFound
	}
	draft, err := s.draftOf(ctx, g, actor, m)
	if err != nil {
		return nil, err
	}
	schema := draft.Schema.clone()
	if err := edit(&schema); err != nil {
		return nil, err
	}
	draft.Schema = schema
	draft.UpdatedAt = s.now()
	if _, err := draft.Save(ctx, g); err != nil {
		return nil, err
	}
	return draft, nil
}

// cleanField trims what a field says and drops the parameters its type does
// not read, so a draft holds no option on a text and no pattern on a date.
func cleanField(f Field) Field {
	f.Key, f.Type = strings.TrimSpace(f.Key), strings.TrimSpace(f.Type)
	f.Label, f.Help, f.Placeholder, f.Group = strings.TrimSpace(f.Label), strings.TrimSpace(f.Help), strings.TrimSpace(f.Placeholder), strings.TrimSpace(f.Group)
	if t, ok := FieldTypeOf(f.Type); ok && !t.TakesOptions() {
		f.Options = nil
	}
	for i := range f.Options {
		f.Options[i].Value, f.Options[i].Label = strings.TrimSpace(f.Options[i].Value), strings.TrimSpace(f.Options[i].Label)
	}
	if f.VisibleWhen != nil && strings.TrimSpace(f.VisibleWhen.Field) == "" {
		f.VisibleWhen = nil
	}
	return f
}

// checkNewField reports what is wrong with a field the builder is adding or
// changing, before it reaches the draft: the same checks publishing runs, for
// the one field, against the fields above it.
func checkNewField(f Field, before []Field, others []Field) validation.Errors {
	e := validation.Errors{}
	if !fieldKeyPattern.MatchString(f.Key) {
		e.Add("key", message("field_key"))
	}
	for _, o := range others {
		if o.Key == f.Key {
			e.Add("key", message("field_key_taken"))
		}
	}
	if _, ok := FieldTypeOf(f.Type); !ok {
		e.Add("type", message("field_type"))
		return e
	}
	// The messages are already the catalogue's, from checkField.
	e["field"] = append(e["field"], checkField(f, before)...)
	if len(e["field"]) == 0 {
		delete(e, "field")
	}
	return e
}

// AddPayoutField adds a field at the end of a method's draft.
func (s *InvestorService) AddPayoutField(ctx context.Context, actor security.Subject, methodID string, in Field) (*PayoutMethodVersion, error) {
	in = cleanField(in)
	g, err := security.Authorize(ctx, s.policy, actor, PayoutMethodsManage, Investor{})
	if err != nil {
		return nil, err
	}
	return s.editDraft(ctx, g, actor, PayoutMethods(s.db).WhereKey(methodID), func(schema *Schema) error {
		if len(schema.Fields) >= MaxSchemaFields {
			return validation.Errors{"fields": {message("schema_too_many", map[string]any{"max": MaxSchemaFields})}}
		}
		if errs := checkNewField(in, schema.Fields, schema.Fields); errs.Any() {
			return errs
		}
		schema.Fields = append(schema.Fields, in)
		if len(schema.Label.Fields) == 0 {
			schema.Label.Fields = []string{in.Key}
		}
		return nil
	})
}

// UpdatePayoutField changes a field of a method's draft in place. Its key
// stays: the values of the accounts are kept under it.
func (s *InvestorService) UpdatePayoutField(ctx context.Context, actor security.Subject, methodID, key string, in Field) (*PayoutMethodVersion, error) {
	in.Key = key
	in = cleanField(in)
	g, err := security.Authorize(ctx, s.policy, actor, PayoutMethodsManage, Investor{})
	if err != nil {
		return nil, err
	}
	return s.editDraft(ctx, g, actor, PayoutMethods(s.db).WhereKey(methodID), func(schema *Schema) error {
		i := schema.index(key)
		if i < 0 {
			return ErrNotFound
		}
		others := append(append([]Field{}, schema.Fields[:i]...), schema.Fields[i+1:]...)
		if errs := checkNewField(in, schema.Fields[:i], others); errs.Any() {
			return errs
		}
		schema.Fields[i] = in
		return nil
	})
}

// RemovePayoutField takes a field out of a method's draft, and out of the
// label and of every field that was shown by it.
func (s *InvestorService) RemovePayoutField(ctx context.Context, actor security.Subject, methodID, key string) (*PayoutMethodVersion, error) {
	g, err := security.Authorize(ctx, s.policy, actor, PayoutMethodsManage, Investor{})
	if err != nil {
		return nil, err
	}
	return s.editDraft(ctx, g, actor, PayoutMethods(s.db).WhereKey(methodID), func(schema *Schema) error {
		i := schema.index(key)
		if i < 0 {
			return ErrNotFound
		}
		schema.Fields = append(schema.Fields[:i], schema.Fields[i+1:]...)
		schema.Label.Fields = slices.DeleteFunc(schema.Label.Fields, func(k string) bool { return k == key })
		for j := range schema.Fields {
			if w := schema.Fields[j].VisibleWhen; w != nil && w.Field == key {
				schema.Fields[j].VisibleWhen = nil
			}
			if schema.Fields[j].Validator.Sibling == key {
				schema.Fields[j].Validator.Sibling = ""
			}
		}
		return nil
	})
}

// MovePayoutField moves a field of a method's draft one place up or down.
func (s *InvestorService) MovePayoutField(ctx context.Context, actor security.Subject, methodID, key, direction string) (*PayoutMethodVersion, error) {
	if direction != "up" && direction != "down" {
		return nil, validation.Errors{"direction": {message("move_direction")}}
	}
	g, err := security.Authorize(ctx, s.policy, actor, PayoutMethodsManage, Investor{})
	if err != nil {
		return nil, err
	}
	return s.editDraft(ctx, g, actor, PayoutMethods(s.db).WhereKey(methodID), func(schema *Schema) error {
		i := schema.index(key)
		if i < 0 {
			return ErrNotFound
		}
		j := i - 1
		if direction == "down" {
			j = i + 1
		}
		if j < 0 || j >= len(schema.Fields) {
			return nil
		}
		schema.Fields[i], schema.Fields[j] = schema.Fields[j], schema.Fields[i]
		return nil
	})
}

// SetPayoutRules sets the rules of a method's draft beyond its fields: the
// holder, the payment's identifier and the label.
func (s *InvestorService) SetPayoutRules(ctx context.Context, actor security.Subject, methodID string, in PayoutRules) (*PayoutMethodVersion, error) {
	e := validation.Errors{}
	if _, ok := ProofPatternOf(in.Proof); !ok {
		e.Add("proof", message("proof_key"))
	}
	if utf8.RuneCountInString(in.LabelPrefix) > maxShortLen {
		e.Add("label_prefix", message("max_length", map[string]any{"max": maxShortLen}))
	}
	if e.Any() {
		return nil, e
	}
	g, err := security.Authorize(ctx, s.policy, actor, PayoutMethodsManage, Investor{})
	if err != nil {
		return nil, err
	}
	return s.editDraft(ctx, g, actor, PayoutMethods(s.db).WhereKey(methodID), func(schema *Schema) error {
		var fields []string
		for _, key := range in.LabelFields {
			if key = strings.TrimSpace(key); key == "" || slices.Contains(fields, key) {
				continue
			}
			if _, ok := schema.Field(key); !ok {
				return validation.Errors{"label_fields": {message("label_field")}}
			}
			fields = append(fields, key)
		}
		schema.HolderMustMatch, schema.Proof = in.HolderMustMatch, in.Proof
		schema.Label = LabelSpec{Prefix: in.LabelPrefix, Fields: fields}
		return nil
	})
}

// PublishPreview is what publishing a method's draft would change: the
// fields added, removed and changed, the rules changed, how many accounts
// and investors hold the method -- who keep their accounts, read by the
// version they were declared with -- and what keeps the draft from being
// published.
type PublishPreview struct {
	Method              *PayoutMethod
	Draft, Current      *PayoutMethodVersion
	Changes             []FieldChange
	Rules               []string
	Accounts, Investors int
	Problems            validation.Errors
}

// PreviewPublication answers what publishing a method's draft would do.
func (s *InvestorService) PreviewPublication(ctx context.Context, actor security.Subject, methodID string) (*PublishPreview, error) {
	g, err := security.Authorize(ctx, s.policy, actor, PayoutMethodsManage, Investor{})
	if err != nil {
		return nil, err
	}
	m, err := PayoutMethods(s.db).WhereKey(methodID).First(ctx, g)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, ErrNotFound
	}
	view, err := s.methodView(ctx, g, m, true)
	if err != nil {
		return nil, err
	}
	p := &PublishPreview{Method: m, Draft: view.Draft, Current: view.Current, Accounts: view.Accounts, Investors: view.Investors}
	if view.Draft == nil {
		p.Problems = validation.Errors{"draft": {message("no_draft")}}
		return p, nil
	}
	var base Schema
	if view.Current != nil {
		base = view.Current.Schema
	}
	p.Changes, p.Rules = base.Diff(view.Draft.Schema)
	p.Problems = view.Draft.Schema.Check()
	return p, nil
}

// PublishPayoutMethod fixes a method's draft as its new version: the one new
// accounts are declared with. The accounts already declared keep theirs.
func (s *InvestorService) PublishPayoutMethod(ctx context.Context, actor security.Subject, methodID string) (*PayoutMethodVersion, error) {
	g, err := security.Authorize(ctx, s.policy, actor, PayoutMethodsManage, Investor{})
	if err != nil {
		return nil, err
	}
	m, err := PayoutMethods(s.db).WhereKey(methodID).First(ctx, g)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, ErrNotFound
	}
	draft, err := PayoutMethodVersions(s.db).Where("method_id", "=", m.ID).Where("status", "=", string(VersionDraft)).First(ctx, g)
	if err != nil {
		return nil, err
	}
	if draft == nil {
		return nil, validation.Errors{"draft": {message("no_draft")}}
	}
	if errs := draft.Schema.Check(); errs.Any() {
		return nil, errs
	}
	now := s.now()
	if err := draft.Publish(actor.ID, now); err != nil {
		return nil, validation.Errors{"draft": {message("no_draft")}}
	}
	m.CurrentVersion, m.UpdatedAt = draft.Version, now
	err = database.Transaction(ctx, s.db, func(ctx context.Context) error {
		if _, err := draft.Save(ctx, g); err != nil {
			return err
		}
		_, err := m.Save(ctx, g)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := s.record(ctx, g, actor, EventPayoutMethodPublished, "investor_payout_method", m.ID, map[string]any{"slug": m.Slug, "version": draft.Version, "fields": len(draft.Schema.Fields)}); err != nil {
		return nil, err
	}
	return draft, nil
}

// ActivatePayoutMethod offers a method to the investors.
func (s *InvestorService) ActivatePayoutMethod(ctx context.Context, actor security.Subject, methodID string) (*PayoutMethod, error) {
	g, err := security.Authorize(ctx, s.policy, actor, PayoutMethodsManage, Investor{})
	if err != nil {
		return nil, err
	}
	m, err := PayoutMethods(s.db).WhereKey(methodID).First(ctx, g)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, ErrNotFound
	}
	if err := m.Activate(s.now()); err != nil {
		return nil, validation.Errors{"status": {message("not_published")}}
	}
	if _, err := m.Save(ctx, g); err != nil {
		return nil, err
	}
	if err := s.record(ctx, g, actor, EventPayoutMethodActivated, "investor_payout_method", m.ID, map[string]any{"slug": m.Slug}); err != nil {
		return nil, err
	}
	return m, nil
}

// DeactivationImpact is what deactivating a method would touch: the accounts
// and the investors that would stop being paid by it, and the withdrawals
// still waiting on its accounts, which keep it from being deactivated.
type DeactivationImpact struct {
	Method              *PayoutMethod
	Accounts, Investors int
	OpenWithdrawals     int
}

// PayoutMethodImpact answers what deactivating a method would touch.
func (s *InvestorService) PayoutMethodImpact(ctx context.Context, actor security.Subject, methodID string) (*DeactivationImpact, error) {
	g, err := security.Authorize(ctx, s.policy, actor, PayoutMethodsManage, Investor{})
	if err != nil {
		return nil, err
	}
	m, err := PayoutMethods(s.db).WhereKey(methodID).First(ctx, g)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, ErrNotFound
	}
	return s.impactOf(ctx, g, m)
}

// impactOf counts what deactivating the method would touch.
func (s *InvestorService) impactOf(ctx context.Context, g security.Grant, m *PayoutMethod) (*DeactivationImpact, error) {
	view, err := s.methodView(ctx, g, m, true)
	if err != nil {
		return nil, err
	}
	open, err := WithdrawalRecords(s.db).Where("method_id", "=", m.ID).
		WhereIn("status", openWithdrawalStatuses()).Count(ctx, g)
	if err != nil {
		return nil, err
	}
	return &DeactivationImpact{Method: m, Accounts: view.Accounts, Investors: view.Investors, OpenWithdrawals: int(open)}, nil
}

// DeactivatePayoutMethod stops offering a method: no new account is
// declared with it and its accounts take no new withdrawal. It is refused
// while any of its accounts has a withdrawal waiting to be paid.
func (s *InvestorService) DeactivatePayoutMethod(ctx context.Context, actor security.Subject, methodID string) (*DeactivationImpact, error) {
	g, err := security.Authorize(ctx, s.policy, actor, PayoutMethodsManage, Investor{})
	if err != nil {
		return nil, err
	}
	m, err := PayoutMethods(s.db).WhereKey(methodID).First(ctx, g)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, ErrNotFound
	}
	impact, err := s.impactOf(ctx, g, m)
	if err != nil {
		return nil, err
	}
	if impact.OpenWithdrawals > 0 {
		return nil, validation.Errors{"status": {message("method_open_withdrawals")}}
	}
	m.Deactivate(s.now())
	if _, err := m.Save(ctx, g); err != nil {
		return nil, err
	}
	if err := s.record(ctx, g, actor, EventPayoutMethodDeactivated, "investor_payout_method", m.ID, map[string]any{
		"slug": m.Slug, "accounts": impact.Accounts, "investors": impact.Investors,
	}); err != nil {
		return nil, err
	}
	return impact, nil
}
