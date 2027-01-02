package tg

// SetVaultUnlockedFn wires a live Vault unlocked check for TOCTOU-safe snapshot writes.
func (b *GotdBlobStore) SetVaultUnlockedFn(fn func() bool) { b.vaultUnlockedFn = fn }

func (b *GotdBlobStore) isVaultUnlockedLive(fallback bool) bool {
	if b != nil && b.vaultUnlockedFn != nil {
		return b.vaultUnlockedFn()
	}
	return fallback
}

func (b *GotdBlobStore) ensurePullSem() chan struct{} {
	b.pullSemMu.Lock()
	defer b.pullSemMu.Unlock()
	if b.pullSem == nil {
		b.pullSem = make(chan struct{}, 1)
	}
	return b.pullSem
}

func (b *GotdBlobStore) tryAcquirePull() (func(), bool) {
	sem := b.ensurePullSem()
	select {
	case sem <- struct{}{}:
		return func() { <-sem }, true
	default:
		return nil, false
	}
}
