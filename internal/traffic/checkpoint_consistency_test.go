package traffic

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/MoeForge/moego/json"
)

// Validate the persisted view, including unchanged rows omitted by an incremental
// checkpoint. The real store publishes the checked rows in a transaction.
type auditedCheckpointStore struct {
	checkpointStore
	rows map[string]storedKey
}

func (s *auditedCheckpointStore) KVMSet(ctx context.Context, pairs map[string][]byte) error {
	var state storedState
	if err := json.Unmarshal(pairs[stateKey], &state); err != nil {
		return err
	}
	value := state.Unattributed.Total
	days := make(map[int64]storedCounter)
	add := func(out *storedCounter, counter storedCounter) {
		for i := range counter {
			out[i][0] += counter[i][0]
			out[i][1] += counter[i][1]
		}
	}
	for day, counter := range state.Unattributed.Days {
		days[day] = counter
	}
	for _, id := range state.Keys {
		key, exists := s.rows[id]
		if raw, changed := pairs[keyPrefix+id]; changed {
			if err := json.Unmarshal(raw, &key); err != nil {
				return err
			}
			s.rows[id] = key
			exists = true
		}
		if !exists {
			return fmt.Errorf("checkpoint references missing key %q", id)
		}
		add(&value, key.Data.Total)
		for day, counter := range key.Data.Days {
			count := days[day]
			add(&count, counter)
			days[day] = count
		}
	}
	if value != state.Business.Total {
		return fmt.Errorf("global total from a different checkpoint than the keys: totals=%v keys=%v", state.Business.Total, value)
	}
	if len(days) != len(state.Business.Days) {
		return fmt.Errorf("global days from a different checkpoint than the keys")
	}
	for day, counter := range days {
		if state.Business.Days[day] != counter {
			return fmt.Errorf("global day from a different checkpoint than the keys: day=%d global=%v keys=%v", day, state.Business.Days[day], counter)
		}
	}
	return s.checkpointStore.KVMSet(ctx, pairs)
}

func TestBusinessCheckpointCoherentDuringAccounting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "traffic.db")
	c := testCollector(t, nil, path, nil)
	c.store = &auditedCheckpointStore{checkpointStore: c.store, rows: make(map[string]storedKey)}
	meters := make([]*Meter, 7)
	for i := range meters {
		m := c.NewMeter()
		if i == 0 {
			m.Finish()
		} else {
			m.Bind(Identity{Provider: "config-inline", Key: fmt.Sprintf("fixture-%d", i)})
		}
		m.AddRx(HTTP, 3)
		meters[i] = m
	}
	var workers sync.WaitGroup
	start, stop := make(chan struct{}), make(chan struct{})
	for _, meter := range meters {
		workers.Go(func() {
			<-start
			for {
				select {
				case <-stop:
					return
				default:
					meter.AddRx(HTTP, 5)
					meter.AddTx(WebSocket, 7)
					runtime.Gosched()
				}
			}
		})
	}
	close(start)
	var checkpointErr error
	for i := 0; i < 12 && checkpointErr == nil; i++ {
		checkpointErr = c.Flush(t.Context())
	}
	close(stop)
	workers.Wait()
	if checkpointErr != nil {
		t.Fatal(checkpointErr)
	}
	if err := c.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	reopened := testCollector(t, nil, path, nil)
	before, after := c.Summary(), reopened.Summary()
	if before.Business.Total.TotalBytes == 0 || before.Business.Total.TotalBytes != after.Business.Total.TotalBytes || before.Business.Today.TotalBytes != after.Business.Today.TotalBytes {
		t.Fatalf("restart did not restore the final checkpoint: before=%+v after=%+v", before.Business, after.Business)
	}
}
