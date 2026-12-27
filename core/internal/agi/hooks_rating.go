package agi

import (
	"context"
	"log"

	"anycall-switch/internal/lerg"
	"anycall-switch/internal/store"
)

// adjustSell may change the sell price: NPA-NXX rates, US jurisdiction (LERG) and surcharges.
// Owned by the rates module. Any error leaves the price as it was.
func (e *Engine) adjustSell(ctx context.Context, db store.Querier, acc account, src, dst string, sell pricedRate) pricedRate {
	var plan int64
	if acc.planID.Valid {
		plan = acc.planID.Int64
	}
	out, _, err := lerg.Adjust(ctx, db, lerg.In{PlanID: plan, CustomerID: acc.custID, Src: src, Dst: dst, Sell: sell.Rate})
	if err != nil {
		log.Printf("rates: price adjust for %s skipped: %v", dst, err)
		return sell
	}
	sell.Rate = out
	return sell
}
