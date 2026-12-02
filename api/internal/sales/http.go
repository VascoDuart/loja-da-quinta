package sales

import (
	"context"
	"errors"
	"net/http"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/VascoDuart/loja-da-quinta/api/internal/httpapi/gen"
	"github.com/VascoDuart/loja-da-quinta/api/internal/httpapi/problems"
	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/identity"
	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/quantity"
)

// Endpoints implements the operations of the sales and reports tags of the
// OpenAPI: reports are read from the sales, which only this module reads.
type Endpoints struct{ svc *Service }

// NewEndpoints creates the handlers.
func NewEndpoints(svc *Service) *Endpoints { return &Endpoints{svc: svc} }

const (
	msgForbidden       = "Não tens permissão para registar vendas."
	msgForbiddenList   = "Só o gestor pode consultar as vendas."
	msgForbiddenVoid   = "Só o gestor pode anular vendas."
	msgForbiddenReport = "Só o gestor pode consultar os relatórios."
	msgSaleNotFound    = "Esta venda não existe. Recarrega a lista de vendas."
	msgKeyReused       = "Este pedido de venda já foi usado para outro carrinho. Recarrega a página e volta a confirmar."
)

func (h *Endpoints) CreateSale(ctx context.Context, req gen.CreateSaleRequestObject) (gen.CreateSaleResponseObject, error) {
	in := NewSale{Payment: Payment(req.Body.Payment), Items: make([]ItemInput, len(req.Body.Items))}
	for i, it := range req.Body.Items {
		in.Items[i] = ItemInput{ProductID: it.ProductId, QuantityMilli: it.QuantityMilli}
	}
	sale, created, err := h.svc.Register(ctx, actor(ctx), req.Params.IdempotencyKey, in)
	var (
		ve    *ValidationError
		short *InsufficientStockError
	)
	switch {
	case errors.Is(err, identity.ErrForbidden):
		return gen.CreateSale403ApplicationProblemPlusJSONResponse(problems.New(ctx, http.StatusForbidden, msgForbidden)), nil
	case errors.As(err, &short):
		return gen.CreateSale409ApplicationProblemPlusJSONResponse(problems.New(ctx, http.StatusConflict, shortageMessage(short))), nil
	case errors.Is(err, ErrKeyReused):
		return gen.CreateSale422ApplicationProblemPlusJSONResponse(problems.New(ctx, http.StatusUnprocessableEntity, msgKeyReused)), nil
	case errors.As(err, &ve):
		return gen.CreateSale422ApplicationProblemPlusJSONResponse(problems.New(ctx, http.StatusUnprocessableEntity, ve.Message)), nil
	case err != nil:
		return nil, err
	}
	if created {
		return gen.CreateSale201JSONResponse(toSale(sale)), nil
	}
	return gen.CreateSale200JSONResponse(toSale(sale)), nil
}

func (h *Endpoints) ListSales(ctx context.Context, req gen.ListSalesRequestObject) (gen.ListSalesResponseObject, error) {
	var day time.Time
	if req.Params.Date != nil {
		day = req.Params.Date.Time
	}
	list, err := h.svc.ListDay(ctx, actor(ctx), day)
	switch {
	case errors.Is(err, identity.ErrForbidden):
		return gen.ListSales403ApplicationProblemPlusJSONResponse(problems.New(ctx, http.StatusForbidden, msgForbiddenList)), nil
	case err != nil:
		return nil, err
	}
	out := make(gen.ListSales200JSONResponse, len(list))
	for i, s := range list {
		out[i] = toSale(s)
	}
	return out, nil
}

func (h *Endpoints) VoidSale(ctx context.Context, req gen.VoidSaleRequestObject) (gen.VoidSaleResponseObject, error) {
	sale, err := h.svc.Void(ctx, actor(ctx), req.Id, req.Body.Reason)
	var (
		ve     *ValidationError
		voided *AlreadyVoidedError
	)
	switch {
	case errors.Is(err, identity.ErrForbidden):
		return gen.VoidSale403ApplicationProblemPlusJSONResponse(problems.New(ctx, http.StatusForbidden, msgForbiddenVoid)), nil
	case errors.Is(err, ErrSaleNotFound):
		return gen.VoidSale404ApplicationProblemPlusJSONResponse(problems.New(ctx, http.StatusNotFound, msgSaleNotFound)), nil
	case errors.As(err, &voided):
		return gen.VoidSale409ApplicationProblemPlusJSONResponse(problems.New(ctx, http.StatusConflict,
			"A venda "+voided.Number+" já foi anulada: o stock já tinha sido devolvido.")), nil
	case errors.As(err, &ve):
		return gen.VoidSale422ApplicationProblemPlusJSONResponse(problems.New(ctx, http.StatusUnprocessableEntity, ve.Message)), nil
	case err != nil:
		return nil, err
	}
	return gen.VoidSale200JSONResponse(toSale(sale)), nil
}

func (h *Endpoints) GetSalesReport(ctx context.Context, req gen.GetSalesReportRequestObject) (gen.GetSalesReportResponseObject, error) {
	r, err := h.svc.Report(ctx, actor(ctx), ReportQuery{
		From: req.Params.From.Time, To: req.Params.To.Time, GroupBy: GroupBy(req.Params.GroupBy),
	})
	var ve *ValidationError
	switch {
	case errors.Is(err, identity.ErrForbidden):
		return gen.GetSalesReport403ApplicationProblemPlusJSONResponse(problems.New(ctx, http.StatusForbidden, msgForbiddenReport)), nil
	case errors.As(err, &ve):
		return gen.GetSalesReport422ApplicationProblemPlusJSONResponse(problems.New(ctx, http.StatusUnprocessableEntity, ve.Message)), nil
	case err != nil:
		return nil, err
	}
	return gen.GetSalesReport200JSONResponse(toReport(r)), nil
}

func toReport(r Report) gen.SalesReport {
	out := gen.SalesReport{
		From: openapi_types.Date{Time: r.Query.From}, To: openapi_types.Date{Time: r.Query.To},
		GroupBy:     gen.ReportGroupBy(r.Query.GroupBy),
		Totals:      gen.ReportTotals{SaleCount: r.Totals.SaleCount, TotalCents: r.Totals.TotalCents, VatCents: r.Totals.VatCents},
		Periods:     make([]gen.ReportPeriod, len(r.Periods)),
		Payments:    make([]gen.ReportPayment, len(r.Payments)),
		TopProducts: make([]gen.ReportProduct, len(r.TopProducts)),
	}
	for i, p := range r.Periods {
		out.Periods[i] = gen.ReportPeriod{
			Start: openapi_types.Date{Time: p.Start}, SaleCount: p.SaleCount, TotalCents: p.TotalCents, VatCents: p.VatCents,
		}
	}
	for i, p := range r.Payments {
		out.Payments[i] = gen.ReportPayment{Payment: gen.Payment(p.Payment), SaleCount: p.SaleCount, TotalCents: p.TotalCents}
	}
	for i, p := range r.TopProducts {
		out.TopProducts[i] = gen.ReportProduct{
			ProductId: p.ProductID, ProductName: p.ProductName, Unit: gen.Unit(p.Unit),
			QuantityMilli: p.QuantityMilli, TotalCents: p.TotalCents,
		}
	}
	return out
}

// shortageMessage names the product and how much can still be sold (UC-06
// 7a): the clerk fixes that line and confirms again.
func shortageMessage(e *InsufficientStockError) string {
	if e.AvailableMilli == 0 {
		return e.ProductName + " está esgotado: tira-o da venda para continuar. Nada foi registado."
	}
	return "Não há stock que chegue de " + e.ProductName + ": só há " + quantity.Format(e.AvailableMilli, e.Unit) +
		" à venda. Ajusta a quantidade e confirma de novo. Nada foi registado."
}

func toSale(s Sale) gen.Sale {
	items := make([]gen.SaleItem, len(s.Lines))
	for i, l := range s.Lines {
		items[i] = gen.SaleItem{
			ProductId: l.ProductID, ProductName: l.ProductName, Unit: gen.Unit(l.Unit), QuantityMilli: l.QuantityMilli,
			UnitPriceCents: l.UnitPriceCents, VatRate: gen.VatRate(l.VatRate), LineTotalCents: l.LineTotalCents, VatCents: l.VatCents,
		}
	}
	return gen.Sale{
		Id: s.ID, Number: s.Number, Payment: gen.Payment(s.Payment), Status: gen.SaleStatus(s.Status),
		TotalCents: s.TotalCents, VatCents: s.VatCents, CreatedAt: s.CreatedAt, Items: items,
	}
}

// actor returns who makes the request. Without a session it is an empty
// principal, which the service refuses (the API's RBAC never lets one through).
func actor(ctx context.Context) identity.Principal {
	p, _ := identity.From(ctx)
	return p
}
