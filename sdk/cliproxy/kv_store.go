package cliproxy

import (
	"github.com/router-for-me/CLIProxyAPI/v8/internal/cache"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/home"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/kvstore"
)

func (s *Service) applyKVStoreConfig(cfg *config.Config) error {
	if s == nil {
		return nil
	}
	s.kvStoreMu.Lock()
	defer s.kvStoreMu.Unlock()
	if s.kvStoreClosed {
		return nil
	}
	s.kvStoreManaged = true
	return s.configureKVStoreLocked(cfg)
}

func (s *Service) reloadKVStoreConfig(cfg *config.Config) error {
	if s == nil {
		return nil
	}
	s.kvStoreMu.Lock()
	defer s.kvStoreMu.Unlock()
	if !s.kvStoreManaged || s.kvStoreClosed {
		return nil
	}
	return s.configureKVStoreLocked(cfg)
}

func (s *Service) configureKVStoreLocked(cfg *config.Config) error {
	cache.SetThoughtSignatureTTL(cfg.EffectiveThoughtSignatureTTL())
	if cfg == nil || cfg.Home.Enabled || home.Current() != nil || cfg.KVStore.Disabled {
		return kvstore.ShutdownLocal()
	}
	return kvstore.ConfigureLocal(
		true,
		cfg.EffectiveKVStorePath(),
		kvstore.WithSyncMode(cfg.EffectiveKVStoreSyncMode()),
		kvstore.WithSyncInterval(cfg.EffectiveKVStoreSyncInterval()),
		kvstore.WithTTLRefreshThreshold(cfg.EffectiveKVStoreTTLRefreshThreshold()),
	)
}

func (s *Service) shutdownKVStore() error {
	if s == nil {
		return nil
	}
	s.kvStoreMu.Lock()
	defer s.kvStoreMu.Unlock()
	s.kvStoreClosed = true
	if !s.kvStoreManaged {
		return nil
	}
	s.kvStoreManaged = false
	return kvstore.ShutdownLocal()
}
