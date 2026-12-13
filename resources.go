package investor

import (
	"time"

	fhttp "github.com/arandu-io/framework/http"
)

// The responses of the books: declared lists of fields, never the entities,
// so a column added later does not leave through a response nobody reopened --
// and the tenant never leaves at all.

func entryFields(e Entry) map[string]any {
	return map[string]any{
		"id":           e.ID,
		"product_id":   e.ProductID,
		"kind":         string(e.Kind),
		"occurred_at":  e.OccurredAt.UTC().Format(time.RFC3339),
		"occurred_on":  string(e.OccurredOn),
		"gross":        e.Gross,
		"fee":          e.Fee,
		"net":          e.Net,
		"fee_detail":   e.FeeDetail,
		"description":  e.Description,
		"source":       string(e.Source),
		"external_ref": e.ExternalRef,
		"reverses_id":  e.ReversesID,
	}
}

type entryResource struct{ e Entry }

func (r entryResource) ToArray() map[string]any { return entryFields(r.e) }
func (r entryResource) With() map[string]any    { return nil }

type statementResource struct{ s *Statement }

func (r statementResource) ToArray() map[string]any {
	lines := make([]map[string]any, 0, len(r.s.Lines))
	for _, l := range r.s.Lines {
		row := entryFields(l.Entry)
		row["cost"] = l.Cost
		row["line_net"] = l.Net
		row["estimate"] = r.s.Open[l.Entry.ID]
		lines = append(lines, row)
	}
	return map[string]any{
		"contract_id": r.s.Contract.ID,
		"lines":       lines,
		"totals": map[string]any{
			"gross": r.s.Gross, "fees": r.s.Fees, "costs": r.s.Costs, "net": r.s.Net,
		},
		"kind":         string(r.s.Contract.Kind.Or()),
		"carried_loss": r.s.CarriedLoss,
	}
}
func (r statementResource) With() map[string]any { return nil }

type projectionResource struct{ p *Projection }

func (r projectionResource) ToArray() map[string]any {
	costs := make([]map[string]any, 0, len(r.p.Costs))
	for _, c := range r.p.Costs {
		products := c.Products
		if products == nil {
			products = []string{}
		}
		costs = append(costs, map[string]any{
			"id": c.Item.ID, "name": c.Item.Name, "category": c.Item.Category,
			"recurrence": string(c.Item.Recurrence), "all_products": bool(c.Item.AllProducts),
			"products": products, "amount_in_period": c.Amount,
		})
	}
	return map[string]any{
		"contract_id":              r.p.Contract.ID,
		"period_start":             string(r.p.PeriodStart),
		"period_end":               string(r.p.PeriodEnd),
		"costs":                    costs,
		"gross":                    r.p.Gross,
		"fees":                     r.p.Fees,
		"projected_costs":          r.p.ProjectedCosts,
		"estimated_net":            r.p.EstimatedNet,
		"estimated_amount":         r.p.EstimatedAmount,
		"estimated_part_gross":     r.p.EstimatedGrossPart,
		"estimated_withheld":       r.p.EstimatedWithheld,
		"carried_in":               r.p.CarriedIn,
		"estimated_carried_out":    r.p.EstimatedCarriedOut,
		"kind":                     string(r.p.Contract.Kind.Or()),
		"estimated_cost_ratio_ppm": r.p.EstimatedCostRatioPPM,
	}
}
func (r projectionResource) With() map[string]any { return nil }

type costsResource []CostView

func (r costsResource) ToArray() map[string]any {
	items := make([]map[string]any, 0, len(r))
	for _, c := range r {
		products := c.Products
		if products == nil {
			products = []string{}
		}
		items = append(items, map[string]any{
			"id": c.Item.ID, "name": c.Item.Name, "category": c.Item.Category,
			"amount": c.Item.Amount, "recurrence": string(c.Item.Recurrence),
			"starts_on": string(c.Item.StartsOn), "ends_on": string(c.Item.EndsOn),
			"all_products": bool(c.Item.AllProducts), "products": products,
		})
	}
	return map[string]any{"items": items}
}
func (r costsResource) With() map[string]any { return nil }

func invoiceFields(i *Invoice) map[string]any {
	return map[string]any{
		"id":             i.ID,
		"investor_id":    i.InvestorID,
		"contract_id":    i.ContractID,
		"period_start":   string(i.PeriodStart),
		"period_end":     string(i.PeriodEnd),
		"gross":          i.Gross,
		"fees":           i.Fees,
		"costs":          i.Costs,
		"net":            i.Net,
		"cost_ratio_ppm": i.CostRatioPPM,
		"share_bps":      i.ShareBps,
		"amount":         i.Amount,
		"part_gross":     i.GrossPart(),
		"carried_in":     i.CarriedIn,
		"carried_out":    i.CarriedOut,
		"withheld_inss":  i.INSSAmount,
		"withheld_irrf":  i.IRRFAmount,
		"status":         string(i.Status),
		"closed_at":      i.ClosedAt.UTC().Format(time.RFC3339),
	}
}

type invoicesResource []*Invoice

func (r invoicesResource) ToArray() map[string]any {
	items := make([]map[string]any, 0, len(r))
	for _, i := range r {
		if i != nil {
			items = append(items, invoiceFields(i))
		}
	}
	return map[string]any{"items": items}
}
func (r invoicesResource) With() map[string]any { return nil }

type closingsResource struct {
	closed []*Invoice
	failed map[string]error
}

func (r closingsResource) ToArray() map[string]any {
	closed := invoicesResource(r.closed).ToArray()["items"]
	// The reason a contract was not closed is logged by the caller, not sent:
	// the admin sees which contracts to look at.
	failed := make([]string, 0, len(r.failed))
	for id := range r.failed {
		failed = append(failed, id)
	}
	return map[string]any{"closed": closed, "failed_contract_ids": failed}
}
func (r closingsResource) With() map[string]any { return nil }

type invoiceViewsResource []InvoiceView

func (r invoiceViewsResource) ToArray() map[string]any {
	items := make([]map[string]any, 0, len(r))
	for _, v := range r {
		inv := v.Invoice
		row := invoiceFields(&inv)
		row["withdrawable"] = v.Withdrawable()
		row["withdrawal"] = nil
		if w := v.Withdrawal; w != nil {
			row["withdrawal"] = map[string]any{
				"id": w.ID, "status": string(w.Status), "rejected_reason": w.RejectedReason,
				"end_to_end_id": w.EndToEndID, "has_receipt": w.ReceiptKey != "",
			}
		}
		items = append(items, row)
	}
	return map[string]any{"items": items}
}
func (r invoiceViewsResource) With() map[string]any { return nil }

// fieldsResource is a response whose fields the handler declared one by one,
// for the small answers that have no entity of their own.
type fieldsResource map[string]any

func (r fieldsResource) ToArray() map[string]any { return r }
func (r fieldsResource) With() map[string]any    { return nil }

// jsonResource is what a handler answers a JSON client with: the contract
// fhttp.Context.JSON takes.
type jsonResource interface {
	ToArray() map[string]any
	With() map[string]any
}

// json answers a JSON client with the resource, and with Config.WithoutCosts
// without any field that speaks of the declared costs.
func (m *Module) json(ctx *fhttp.Context, status int, r jsonResource) error {
	if m.cfg.WithoutCosts {
		r = costless{r}
	}
	return ctx.JSON(status, r)
}

// costFields are the fields of a response that speak of the declared costs:
// an invoice's, a statement's and a projection's.
var costFields = []string{"cost", "costs", "cost_ratio_ppm", "projected_costs", "estimated_cost_ratio_ppm"}

// costless is a response with every cost field taken out, at any depth.
type costless struct{ r jsonResource }

func (c costless) ToArray() map[string]any { return withoutCostFields(c.r.ToArray()) }
func (c costless) With() map[string]any    { return c.r.With() }

// withoutCostFields takes the cost fields out of a response's fields and out
// of every object nested in them.
func withoutCostFields(fields map[string]any) map[string]any {
	for _, key := range costFields {
		delete(fields, key)
	}
	for key, value := range fields {
		fields[key] = withoutCostValue(value)
	}
	return fields
}

func withoutCostValue(value any) any {
	switch v := value.(type) {
	case map[string]any:
		return withoutCostFields(v)
	case []map[string]any:
		for i := range v {
			v[i] = withoutCostFields(v[i])
		}
		return v
	case []any:
		for i := range v {
			v[i] = withoutCostValue(v[i])
		}
		return v
	}
	return value
}
