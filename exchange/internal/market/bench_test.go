package market

import (
	"fmt"
	"testing"
)

// What it costs to remember the names of orders: the last ones of a busy account.
func BenchmarkPlace(b *testing.B) {
	for _, named := range []bool{false, true} {
		b.Run(fmt.Sprintf("named=%v", named), func(b *testing.B) {
			s := New()
			var ids [2]int64
			for i := range ids {
				ids[i] = s.Apply(Command{Open: &Open{Token: fmt.Sprint(i), Cash: 1e15, Shares: map[string]int64{"SMVR": 1e12}}}).ID
			}
			for i := range b.N {
				p := &Place{Account: ids[i%2], Market: "SMVR", Side: []Side{Buy, Sell}[i%2], Kind: Limit, Price: 18400, Qty: 1}
				if named {
					p.Ref = fmt.Sprintf("%032d", i)
				}
				s.Apply(Command{Time: int64(i), Place: p})
			}
		})
	}
}
