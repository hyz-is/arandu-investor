package investor

// The methods every tenant starts with. PIX and TED are the two kinds of
// account earlier releases took, with exactly the fields and the checks
// AddPixAccount and BankAccountRequest had, so nothing changes for an
// investor who already declared one; both start active. Crypto starts as a
// draft for the admin to review. DOC is not among them: the Febraban ended
// it in 2024.

// The slugs of the seeded methods. A slug is the Kind of an account in
// arandu-wallet, which is why TED's is "bank": every bank account declared
// before the methods existed is of that kind.
const (
	MethodPix    = "pix"
	MethodTED    = "bank"
	MethodCrypto = "crypto"
)

// seededMethod is one method a tenant starts with.
type seededMethod struct {
	slug, name, description, icon string
	status                        PayoutMethodStatus
	schema                        Schema
}

// seededMethods are the methods a tenant starts with, their labels written
// in the language the labels speak.
func seededMethods(l Labels) []seededMethod {
	pixKinds := make([]FieldOption, 0, len(PixKeyTypes))
	for _, k := range PixKeyTypes {
		pixKinds = append(pixKinds, FieldOption{Value: k, Label: l.T("pix." + k)})
	}
	accountTypes := make([]FieldOption, 0, len(BankAccountTypes))
	for _, k := range BankAccountTypes {
		accountTypes = append(accountTypes, FieldOption{Value: k, Label: l.T("bank." + k)})
	}
	options := func(prefix string, values ...string) []FieldOption {
		out := make([]FieldOption, 0, len(values))
		for _, v := range values {
			out = append(out, FieldOption{Value: v, Label: l.T(prefix + v)})
		}
		return out
	}
	return []seededMethod{
		{
			slug: MethodPix, name: l.T("method.pix_name"), description: l.T("method.pix_description"), icon: "pix", status: MethodActive,
			schema: Schema{
				Fields: []Field{
					{Key: "key_type", Type: "select", Label: l.T("field.pix_key_type"), Required: true, Options: pixKinds},
					{Key: "key", Type: "text", Label: l.T("field.pix_key"), Required: true, Help: l.T("method.pix_key_help"),
						Validator: Validator{MaxLength: maxNameLen}, MaskedInLists: true, Copyable: true},
				},
				HolderMustMatch: true, Proof: "pix_e2e",
				Label: LabelSpec{Prefix: "PIX ", Fields: []string{"key"}},
			},
		},
		{
			slug: MethodTED, name: l.T("method.ted_name"), description: l.T("method.ted_description"), icon: "bank", status: MethodActive,
			schema: Schema{
				Fields: []Field{
					{Key: "bank", Type: "text", Label: l.T("field.bank"), Required: true, Help: l.T("method.bank_help"),
						Validator: Validator{MaxLength: maxNameLen}, Copyable: true},
					{Key: "branch", Type: "text", Label: l.T("field.branch"), Required: true, Validator: Validator{MaxLength: 12}, Copyable: true},
					{Key: "account_number", Type: "text", Label: l.T("field.account_number"), Required: true, Help: l.T("method.account_help"),
						Validator: Validator{MaxLength: 24}, MaskedInLists: true, Copyable: true},
					{Key: "account_type", Type: "select", Label: l.T("field.account_type"), Required: true, Options: accountTypes},
				},
				HolderMustMatch: true, Proof: "ted",
				Label: LabelSpec{Fields: []string{"bank", "branch", "account_number"}},
			},
		},
		{
			slug: MethodCrypto, name: l.T("method.crypto_name"), description: l.T("method.crypto_description"), icon: "crypto", status: MethodDraft,
			schema: Schema{
				Fields: []Field{
					{Key: "network", Type: "select", Label: l.T("field.network"), Required: true,
						Options: options("network.", "bitcoin", "ethereum", "polygon", "tron")},
					{Key: "asset", Type: "select", Label: l.T("field.asset"), Required: true,
						Options: options("asset.", "btc", "eth", "usdt", "usdc")},
					{Key: "address", Type: "text", Label: l.T("field.address"), Required: true, Help: l.T("method.address_help"),
						Validator: Validator{MaxLength: 128}, MaskedInLists: true, Copyable: true},
					{Key: "memo", Type: "text", Label: l.T("field.memo"), Help: l.T("method.memo_help"),
						Validator: Validator{MaxLength: 64}, Copyable: true},
				},
				Proof: "crypto_tx",
				Label: LabelSpec{Fields: []string{"asset", "address"}},
			},
		},
	}
}
