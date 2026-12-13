package app

import (
	"sync"
	"testing"
)

func TestKeyedLock_SerializesSameKeyAndCleansUp(t *testing.T) {
	k := newKeyedLock()
	var wg sync.WaitGroup
	inside, maxInside := 0, 0
	var mu sync.Mutex
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			unlock := k.Lock("201")
			mu.Lock()
			inside++
			maxInside = max(maxInside, inside)
			mu.Unlock()
			mu.Lock()
			inside--
			mu.Unlock()
			unlock()
		}()
	}
	wg.Wait()
	if maxInside != 1 {
		t.Errorf("hubo %d a la vez con la misma clave", maxInside)
	}
	if len(k.locks) != 0 {
		t.Errorf("quedaron %d claves", len(k.locks))
	}
}
