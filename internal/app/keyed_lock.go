package app

import "sync"

// keyedLock serializa el trabajo por clave (ej. un conjunto): dos
// confirmaciones sobre el mismo conjunto no leen y escriben a la vez. Las
// claves se borran al liberarse, así el mapa no crece.
type keyedLock struct {
	mu    sync.Mutex
	locks map[string]*refMutex
}

type refMutex struct {
	sync.Mutex
	refs int
}

func newKeyedLock() *keyedLock { return &keyedLock{locks: map[string]*refMutex{}} }

// Lock toma la clave y devuelve la función que la libera.
func (k *keyedLock) Lock(key string) func() {
	k.mu.Lock()
	m, ok := k.locks[key]
	if !ok {
		m = &refMutex{}
		k.locks[key] = m
	}
	m.refs++
	k.mu.Unlock()

	m.Lock()
	return func() {
		m.Unlock()
		k.mu.Lock()
		m.refs--
		if m.refs == 0 {
			delete(k.locks, key)
		}
		k.mu.Unlock()
	}
}
