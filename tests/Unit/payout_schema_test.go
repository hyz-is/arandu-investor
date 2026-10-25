package unit_test

import (
	"strings"
	"testing"

	investor "github.com/hyz-is/arandu-investor"
)

// field is one field of the type given, required, with the options and the
// validator a test needs.
func field(key, typ string, change ...func(*investor.Field)) investor.Field {
	f := investor.Field{Key: key, Type: typ, Label: strings.ToUpper(key[:1]) + key[1:], Required: true}
	for _, c := range change {
		c(&f)
	}
	return f
}

func pixKinds(f *investor.Field) {
	f.Options = []investor.FieldOption{{Value: "cpf", Label: "CPF"}, {Value: "cnpj", Label: "CNPJ"}, {Value: "email", Label: "E-mail"},
		{Value: "phone", Label: "Celular"}, {Value: "random", Label: "Aleatória"}}
}

func TestEveryFieldTypeTakesWhatItShouldAndRefusesTheRest(t *testing.T) {
	t.Parallel()
	min, max := int64(1), int64(10)
	cases := []struct {
		field    investor.Field
		siblings map[string]string
		valid    map[string]string // typed -> stored
		invalid  []string
	}{
		{field("name", "text", func(f *investor.Field) { f.Validator.MaxLength = 5 }), nil,
			map[string]string{" Ana ": "Ana"}, []string{"Ana Souza"}},
		{field("note", "textarea", func(f *investor.Field) { f.Validator.MinLength = 3 }), nil,
			map[string]string{"um\r\ndois": "um\ndois"}, []string{"ab"}},
		{field("count", "number", func(f *investor.Field) { f.Validator.Min, f.Validator.Max = &min, &max }), nil,
			map[string]string{"07": "7"}, []string{"0", "11", "1.5", "dez"}},
		{field("kind", "select", func(f *investor.Field) { f.Options = []investor.FieldOption{{Value: "a", Label: "A"}} }), nil,
			map[string]string{"a": "a"}, []string{"b"}},
		{field("choice", "radio", func(f *investor.Field) { f.Options = []investor.FieldOption{{Value: "x", Label: "X"}} }), nil,
			map[string]string{"x": "x"}, []string{"y"}},
		{field("agree", "checkbox"), nil, map[string]string{"1": "1", "on": "1", "0": "0"}, []string{"talvez"}},
		{field("born", "date"), nil, map[string]string{"2026-10-05": "2026-10-05"}, []string{"05/10/2026", "2026-02-30"}},
		{field("mail", "email"), nil, map[string]string{" Ana@Example.com ": "ana@example.com"}, []string{"ana@", "ana"}},
		{field("phone", "phone_br"), nil, map[string]string{"(11) 98765-4321": "11987654321"}, []string{"1234"}},
		{field("cpf", "cpf"), nil, map[string]string{"529.982.247-25": "52998224725"}, []string{"529.982.247-24"}},
		{field("cnpj", "cnpj"), nil, map[string]string{"11.222.333/0001-81": "11222333000181"}, []string{"11.222.333/0001-80"}},
		{field("doc", "cpf_cnpj"), nil, map[string]string{"52998224725": "52998224725", "11222333000181": "11222333000181"}, []string{"123"}},
		{field("bank", "bank_code"), nil, map[string]string{"341": "341", "001": "001"}, []string{"34", "3411", "abc"}},
		{field("branch", "bank_branch"), nil, map[string]string{"0001": "0001", "1234-x": "1234-X"}, []string{"12345-67", "ag1"}},
		{field("account", "bank_account"), nil, map[string]string{"12345-6": "12345-6", "123456": "12345-6"}, []string{"12-34", "x"}},
		{field("key", "pix_key", func(f *investor.Field) { f.Validator.Sibling = "key_type" }), map[string]string{"key_type": "cpf"},
			map[string]string{"529.982.247-25": "52998224725"}, []string{"ana@example.com"}},
		{field("key", "pix_key", func(f *investor.Field) { f.Validator.Sibling = "key_type" }), map[string]string{"key_type": "email"},
			map[string]string{"Ana@Example.com": "ana@example.com"}, []string{"52998224725"}},
		{field("key", "pix_key", func(f *investor.Field) { f.Validator.Sibling = "key_type" }), map[string]string{"key_type": "phone"},
			map[string]string{"+55 11 98765-4321": "+5511987654321"}, []string{"123"}},
		{field("key", "pix_key", func(f *investor.Field) { f.Validator.Sibling = "key_type" }), map[string]string{"key_type": "random"},
			map[string]string{"123E4567-E89B-12D3-A456-426614174000": "123e4567-e89b-12d3-a456-426614174000"}, []string{"not-a-uuid"}},
		{field("code", "pattern", func(f *investor.Field) { f.Validator.Pattern = `[A-Z]{3}-[0-9]{2}` }), nil,
			map[string]string{"ABC-12": "ABC-12"}, []string{"ABC-123", "abc-12"}},
	}
	for _, c := range cases {
		typ, ok := investor.FieldTypeOf(c.field.Type)
		if !ok {
			t.Fatalf("the catalogue has no %s", c.field.Type)
		}
		values := map[string]string{}
		for k, v := range c.siblings {
			values[k] = v
		}
		for typed, want := range c.valid {
			got, refusal := typ.Normalize(c.field, typed, values)
			if refusal != "" || got != want {
				t.Errorf("%s(%q): stored %q, refused %q; want %q", c.field.Type, typed, got, refusal, want)
			}
		}
		for _, typed := range c.invalid {
			if _, refusal := typ.Normalize(c.field, typed, values); refusal == "" {
				t.Errorf("%s(%q) was taken", c.field.Type, typed)
			}
		}
	}
	if len(investor.FieldTypes()) != 17 {
		t.Errorf("the catalogue has %d types: %v", len(investor.FieldTypes()), investor.FieldTypes())
	}
	if _, ok := investor.FieldTypeOf("crypto_address"); ok {
		t.Error("crypto_address is in the catalogue, though no module owns its validation yet")
	}
}

func TestEveryFieldTypeMasksWhatAListShows(t *testing.T) {
	t.Parallel()
	for typ, value := range map[string]string{"cpf": "52998224725", "email": "ana@example.com", "text": "12345-6", "phone_br": "11987654321"} {
		ft, _ := investor.FieldTypeOf(typ)
		masked := ft.Mask(field("x", typ), value)
		if masked == value || masked == "" {
			t.Errorf("%s masks %q as %q", typ, value, masked)
		}
	}
	cpf, _ := investor.FieldTypeOf("cpf")
	if got := cpf.Display(field("x", "cpf"), "52998224725"); got != "529.982.247-25" {
		t.Errorf("a CPF displays as %q", got)
	}
}

func validSchema() investor.Schema {
	return investor.Schema{
		Fields: []investor.Field{
			field("key_type", "select", pixKinds),
			field("key", "pix_key", func(f *investor.Field) { f.Validator.Sibling = "key_type"; f.MaskedInLists = true }),
			field("note", "text", func(f *investor.Field) {
				f.Required = true
				f.VisibleWhen = &investor.VisibleWhen{Field: "key_type", In: []string{"random"}}
			}),
		},
		Proof: "pix_e2e", Label: investor.LabelSpec{Prefix: "PIX ", Fields: []string{"key"}},
	}
}

func TestASchemaIsCheckedBeforeItIsPublished(t *testing.T) {
	t.Parallel()
	if errs := validSchema().Check(); errs.Any() {
		t.Fatalf("a valid schema was refused: %v", errs)
	}
	for name, change := range map[string]func(*investor.Schema){
		"no field":           func(s *investor.Schema) { s.Fields = nil },
		"a key in camelCase": func(s *investor.Schema) { s.Fields[0].Key = "keyType" },
		"a repeated key":     func(s *investor.Schema) { s.Fields[1].Key = "key_type" },
		"an unknown type":    func(s *investor.Schema) { s.Fields[2].Type = "crypto_address" },
		"no label":           func(s *investor.Schema) { s.Fields[2].Label = "" },
		"a select with no options": func(s *investor.Schema) {
			s.Fields[0].Options = nil
		},
		"an option twice": func(s *investor.Schema) {
			s.Fields[0].Options = append(s.Fields[0].Options, s.Fields[0].Options[0])
		},
		"options on a text": func(s *investor.Schema) {
			s.Fields[2].Options = []investor.FieldOption{{Value: "a", Label: "A"}}
		},
		"visibility by a later field": func(s *investor.Schema) {
			s.Fields[0].VisibleWhen = &investor.VisibleWhen{Field: "note", In: []string{"x"}}
		},
		"visibility by a value the choice lacks": func(s *investor.Schema) {
			s.Fields[2].VisibleWhen.In = []string{"bitcoin"}
		},
		"a PIX key with no sibling": func(s *investor.Schema) { s.Fields[1].Validator.Sibling = "" },
		"a pattern that does not compile": func(s *investor.Schema) {
			s.Fields[2].Type, s.Fields[2].Validator.Pattern = "pattern", "[a-"
		},
		"a pattern too long": func(s *investor.Schema) {
			s.Fields[2].Type, s.Fields[2].Validator.Pattern = "pattern", strings.Repeat("a", 201)
		},
		"an unknown proof": func(s *investor.Schema) { s.Proof = "boleto" },
		"a label of a missing field": func(s *investor.Schema) {
			s.Label.Fields = []string{"bank"}
		},
		"too many fields": func(s *investor.Schema) {
			for i := 0; i < 30; i++ {
				s.Fields = append(s.Fields, field("extra_"+string(rune('a'+i%26))+string(rune('a'+i/26)), "text"))
			}
		},
	} {
		s := validSchema()
		change(&s)
		if errs := s.Check(); !errs.Any() {
			t.Errorf("%s: the schema was taken", name)
		}
	}
}

func TestTheServerReadsAnAccountByItsSchemaAndNothingElse(t *testing.T) {
	t.Parallel()
	s := validSchema()

	values, errs := s.Validate(map[string]string{"key_type": "email", "key": "Ana@Example.com"})
	if errs.Any() || values["key"] != "ana@example.com" {
		t.Fatalf("a valid account: %v, %v", values, errs)
	}
	// The note is asked for only with a random key; with an e-mail it is
	// dropped, not required.
	if _, ok := values["note"]; ok {
		t.Fatal("a field that was not visible was kept")
	}
	if _, errs := s.Validate(map[string]string{"key_type": "random", "key": "123e4567-e89b-12d3-a456-426614174000"}); len(errs.Get("detail_note")) == 0 {
		t.Fatal("a visible required field left empty was taken")
	}
	if _, errs := s.Validate(map[string]string{"key_type": "email", "key": "ana@example.com", "owner": "x"}); len(errs.Get("detail_owner")) == 0 {
		t.Fatal("a key outside the schema was taken")
	}
	if _, errs := s.Validate(map[string]string{"key_type": "cpf", "key": "ana@example.com"}); len(errs.Get("detail_key")) == 0 {
		t.Fatal("a key of the wrong kind was taken")
	}
	if got := s.MaskedLabelOf(values); got == s.LabelOf(values) || !strings.HasPrefix(got, "PIX ") {
		t.Fatalf("the masked label is %q and the label %q", got, s.LabelOf(values))
	}
}

func TestPublishingShowsWhatChanges(t *testing.T) {
	t.Parallel()
	before := validSchema()
	after := validSchema()
	after.Fields[1].Label = "Chave"
	after.Fields = append(after.Fields[:2], field("memo", "text"))
	after.Proof = "any"
	changes, rules := before.Diff(after)
	kinds := map[string]string{}
	for _, c := range changes {
		kinds[c.Key] = c.Kind
	}
	if kinds["key"] != "changed" || kinds["memo"] != "added" || kinds["note"] != "removed" || len(rules) != 1 || rules[0] != "proof" {
		t.Fatalf("the diff is %+v, rules %v", changes, rules)
	}
}

func TestAPaymentIdentifierIsCheckedByItsMethodsPattern(t *testing.T) {
	t.Parallel()
	for key, cases := range map[string]map[string]bool{
		"pix_e2e":   {"E00000000202610201200ABCDEFGHIJK": true, "e00000000202610201200abcdefghijk": true, "E2E-1": false},
		"ted":       {"TED-0001/2026": true, "1": false},
		"crypto_tx": {strings.Repeat("ab", 32): true, "0x" + strings.Repeat("AB", 32): true, strings.Repeat("ab", 31): false},
		"any":       {"abcd": true, "a b": false},
	} {
		p, ok := investor.ProofPatternOf(key)
		if !ok {
			t.Fatalf("no proof pattern %s", key)
		}
		for id, want := range cases {
			if _, got := p.Normalize(id); got != want {
				t.Errorf("%s(%q) = %v, want %v", key, id, got, want)
			}
		}
	}
	p, _ := investor.ProofPatternOf("pix_e2e")
	if id, _ := p.Normalize(" e00000000202610201200abcdefghijk "); id != "E00000000202610201200ABCDEFGHIJK" {
		t.Errorf("the E2E is stored as %q", id)
	}
}
