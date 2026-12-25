package store

import (
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// The server and a CLI command each open the database themselves.
func TestTwoProcessesCanWriteAtOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "market.db")
	var wg sync.WaitGroup
	for n := range 3 {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if err := s.SaveInstrument(Instrument{ID: "a", Kind: "stock", Source: "stooq", Symbol: "a", Name: "A", Enabled: true}); err != nil {
			t.Fatal(err)
		}
		wg.Go(func() {
			for i := range 100 {
				ts := Stamp(time.Unix(int64(n*1000+i), 0))
				if err := s.SaveQuotes("2026-03-04", time.Now(), map[string]Quote{"a": {Price: 1, TS: ts}}); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	wg.Wait()
}
