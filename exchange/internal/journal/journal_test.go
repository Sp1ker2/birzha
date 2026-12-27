package journal

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"birzha/exchange/internal/market"
)

func command(i int) market.Command {
	c := market.Command{Time: 1_800_000_000_000 + int64(i)*50}
	if i < 2 {
		c.Open = &market.Open{Token: fmt.Sprint("t", i), Cash: 1e9, Shares: map[string]int64{"SMVR": 1e6}}
		return c
	}
	side := []market.Side{market.Buy, market.Sell}[i%2]
	c.Place = &market.Place{Account: int64(1 + i%3%2), Market: "SMVR", Side: side, Kind: market.Limit, Price: 18400 + int64(i*7%11)*5, Qty: int64(1 + i%5)}
	return c
}

func save(t *testing.T, s *market.State) []byte {
	t.Helper()
	if err := s.Audit(); err != nil {
		t.Fatal(err)
	}
	data, err := s.Save()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// The power may go off after any byte. The state must then be exactly the one
// after some whole number of commands, and go on working.
func TestPowerCutAtAnyByte(t *testing.T) {
	dir := t.TempDir()
	j, s, err := Open(dir)
	must(t, err)
	states := [][]byte{save(t, s)}
	ends := []int64{0}
	for i := range 40 {
		must(t, j.Append(command(i)))
		must(t, j.Sync())
		s.Apply(command(i))
		states = append(states, save(t, s))
		info, err := j.file.Stat()
		must(t, err)
		ends = append(ends, info.Size())
	}
	log, err := os.ReadFile(name(dir, 0, "log"))
	must(t, err)
	whole := 0
	for cut := 0; cut <= len(log); cut++ {
		if whole+1 < len(ends) && int64(cut) >= ends[whole+1] {
			whole++
		}
		if cut%3 != 0 && int64(cut) != ends[whole] {
			continue
		}
		broken := t.TempDir()
		must(t, os.WriteFile(name(broken, 0, "log"), log[:cut], 0o600))
		j, got, err := Open(broken)
		must(t, err)
		if !bytes.Equal(save(t, got), states[whole]) {
			t.Fatalf("cut at %d: not the state after %d commands", cut, whole)
		}
		must(t, j.Append(command(whole)))
		must(t, j.Close())
		_, again, err := Open(broken)
		must(t, err)
		if again.Seq != int64(whole)+1 {
			t.Fatalf("cut at %d: writing went wrong after the repair", cut)
		}
	}
}

func TestDamageInTheMiddleIsNotHidden(t *testing.T) {
	dir := t.TempDir()
	j, _, err := Open(dir)
	must(t, err)
	for i := range 10 {
		must(t, j.Append(command(i)))
	}
	must(t, j.Close())
	log, err := os.ReadFile(name(dir, 0, "log"))
	must(t, err)
	log[len(log)/2] ^= 1
	must(t, os.WriteFile(name(dir, 0, "log"), log, 0o600))
	if _, _, err := Open(dir); err == nil {
		t.Fatal("confirmed commands were dropped silently")
	}
}

func TestRotation(t *testing.T) {
	dir := t.TempDir()
	j, s, err := Open(dir)
	must(t, err)
	for i := range 100 {
		must(t, j.Append(command(i)))
		s.Apply(command(i))
		if i%20 == 19 {
			must(t, j.Sync())
			must(t, j.Rotate(s))
		}
		if i%30 == 29 {
			must(t, j.Close())
			var got *market.State
			j, got, err = Open(dir)
			must(t, err)
			if !bytes.Equal(save(t, got), save(t, s)) {
				t.Fatal("another state after", i)
			}
			s = got
		}
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(files) != 4 {
		t.Fatal("old files must be removed:", files)
	}
}
