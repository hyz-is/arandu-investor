package investor

import (
	"time"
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
		"public_ref":   e.PublicReference(),
	}
}

type entryResource struct{ e Entry }

func (r entryResource) ToArray() map[string]any { return entryFields(r.e) }
func (r entryResource) With() map[string]any    { return nil }

// revenueFields are the fields of an entry an investor reads when the costs
// are hidden from them -- and the fields every investor reads in place of the
// description and the caller's identifier, which can name a buyer.
func revenueFields(e Entry) map[string]any {
	return map[string]any{
		"public_ref":  e.PublicReference(),
		"product_id":  e.ProductID,
		"kind":        string(e.Kind),
		"occurred_on": string(e.OccurredOn),
		"gross":       e.Gross,
	}
}

type statementResource struct{ s *Statement }

func (r statementResource) ToArray() map[string]any {
	lines := make([]map[string]any, 0, len(r.s.Lines))
	for _, l := range r.s.Lines {
		// The statement is the investor's: the buyer's description and the
		// caller's identifier are never in it, whoever asks.
		row := revenueFields(l.Entry)
		if r.s.ShowCosts {
			row["fee"], row["fee_detail"], row["net"] = l.Entry.Fee, l.Entry.FeeDetail, l.Entry.Net
			row["cost"], row["line_net"], row["estimate"] = l.Cost, l.Net, r.s.Open[l.Entry.ID]
		}
		lines = append(lines, row)
	}
	totals := map[string]any{"gross": r.s.Gross}
	if r.s.ShowCosts {
		totals["fees"], totals["costs"], totals["net"] = r.s.Fees, r.s.Costs, r.s.Net
	}
	return map[string]any{
		"contract_id": r.s.Contract.ID,
		"share_base":  string(r.s.Contract.ShareBase),
		"show_costs":  r.s.ShowCosts,
		"lines":       lines,
		"totals":      totals,
	}
}
func (r statementResource) With() map[string]any { return nil }

type projectionResource struct{ p *Projection }

func (r projectionResource) ToArray() map[string]any {
	if !r.p.ShowCosts {
		return map[string]any{
			"contract_id":      r.p.Contract.ID,
			"period_start":     string(r.p.PeriodStart),
			"period_end":       string(r.p.PeriodEnd),
			"share_base":       string(r.p.Contract.ShareBase),
			"show_costs":       false,
			"gross":            r.p.Gross,
			"estimated_amount": r.p.EstimatedAmount,
		}
	}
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
		"share_base":               string(r.p.Contract.ShareBase),
		"show_costs":               true,
		"period_start":             string(r.p.PeriodStart),
		"period_end":               string(r.p.PeriodEnd),
		"costs":                    costs,
		"gross":                    r.p.Gross,
		"fees":                     r.p.Fees,
		"projected_costs":          r.p.ProjectedCosts,
		"estimated_net":            r.p.EstimatedNet,
		"estimated_amount":         r.p.EstimatedAmount,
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
		"share_base":     string(i.ShareBase),
		"amount":         i.Amount,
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
		if !v.ShowCosts {
			delete(row, "fees")
			delete(row, "costs")
			delete(row, "net")
			delete(row, "cost_ratio_ppm")
		}
		row["show_costs"] = v.ShowCosts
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
