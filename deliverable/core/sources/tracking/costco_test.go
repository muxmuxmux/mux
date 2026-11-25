package tracking

import (
	"context"
	"testing"
	"time"

	trk "most/core/tracking"
)

// A shop whose subject names the order bare ("order 1180012345"), whose buttons go through a
// click-tracking redirect, and whose text/plain part is its HTML source again: the confirmation is
// the order, and the shipping email's UPS parcel is its parcel. Fictional order and 1Z numbers.
func TestABareOrderNumberAndAnHTMLPlainPartGiveTheOrder(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.live()
	page := func(lead, extra string) string {
		return `<html><body><table border="0" width="100%"><tr><td><p>` + lead + `</p>` + extra +
			`<p>Estimated Delivery: Thursday, December 3</p>
			<a href="https://orders.costco.ca/e/abc123?p=xyz">View order details</a>
			<p>View order details (https://www.costco.ca/OrderStatusDetailsView?orderId=1180012345)</p>
			<table border="0"><tr><td>Order Placed</td><td>Shipped</td><td>Delivered</td></tr></table></td></tr></table></body></html>`
	}
	conf := page("Thank you for ordering!", "")
	f.altPlain = conf
	f.email(f.now, "costco@orders.costco.ca", "Costco", "Your Costco.ca order 1180012345 is confirmed!", "", conf, dmarc("costco.ca"))
	ship := page("Your order has shipped!", `<p>UPS tracking number: `+upsNum+`</p>`)
	f.altPlain = ship
	f.email(f.now.Add(24*time.Hour), "costco@orders.costco.ca", "Costco", "Your Costco.ca order 1180012345 has shipped!", "", ship, dmarc("costco.ca"))
	f.scan()
	orders, parcels := f.orders(), f.all()
	if len(orders) != 1 || orders[0].status != trk.StageShipped || len(parcels) != 1 || parcels[0].status != trk.StageShipped {
		t.Fatalf("one order and its parcel: %+v %+v", orders, parcels)
	}
	if n := len(f.items(orders[0].conv)); n != 2 {
		t.Fatalf("the order holds both emails: %d", n)
	}
	oc, _ := f.e.Card(ctx, orders[0].conv)
	if len(oc.Legs) != 1 || oc.Legs[0].ConversationID != parcels[0].conv {
		t.Fatalf("the order lists its parcel: %+v", oc.Legs)
	}
	pc, _ := f.e.Card(ctx, parcels[0].conv)
	r, _ := f.e.loadRow(ctx, parcels[0].id)
	want := time.Date(2026, 12, 3, 0, 0, 0, 0, toronto)
	if pc.OrderConversationID != orders[0].conv || r == nil || !time.UnixMilli(r.card.ExpectedTS).In(toronto).Equal(want) {
		t.Fatalf("parcel: order %d, expected %v", pc.OrderConversationID, r.card.ExpectedTS)
	}
}
