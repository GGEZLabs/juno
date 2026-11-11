package local

import (
	"os"
	"path/filepath"
	"testing"

	"cosmossdk.io/log/v2"
	cometdb "github.com/cometbft/cometbft-db"
	tmstore "github.com/cometbft/cometbft/store"
	dbm "github.com/cosmos/cosmos-db"
	"github.com/cosmos/cosmos-sdk/store/v2"
	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	"github.com/stretchr/testify/require"
)

// runtime.App (embedded in vvtxchain's App) exposes this same method.
type storeKeyProvider struct {
	keys []storetypes.StoreKey
}

func (a storeKeyProvider) GetStoreKeys() []storetypes.StoreKey { return a.keys }

func TestMountStoresAndLoadHeight(t *testing.T) {
	db := dbm.NewMemDB()
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	blockDB := cometdb.NewMemDB()
	t.Cleanup(func() { require.NoError(t, blockDB.Close()) })
	logger := log.NewNopLogger()
	source := Source{
		Cms:        store.NewCommitMultiStore(db, logger),
		Logger:     logger,
		BlockStore: tmstore.NewBlockStore(blockDB),
	}
	kvKey := storetypes.NewKVStoreKey("evm")
	transientKey := storetypes.NewTransientStoreKey("transient:params")
	memoryKey := storetypes.NewMemoryStoreKey("memory")
	objectKey := storetypes.NewObjectStoreKey("evm_object")
	require.NoError(t, source.MountStores(storeKeyProvider{[]storetypes.StoreKey{
		kvKey, transientKey, memoryKey, objectKey,
	}}))
	require.NoError(t, source.InitStores())

	// Write through a cache, as required by store v2, then read both versions
	// using the exact key instances supplied by the application.
	for _, value := range []string{"first", "second"} {
		cache := source.Cms.CacheMultiStore()
		cache.GetKVStore(kvKey).Set([]byte("key"), []byte(value))
		cache.GetKVStore(transientKey).Set([]byte("temporary"), []byte("value"))
		cache.GetKVStore(memoryKey).Set([]byte("memory"), []byte("value"))
		cache.GetObjKVStore(objectKey).Set([]byte("object"), value)
		cache.Write()
		source.Cms.Commit()
	}
	for i, expected := range []string{"first", "second"} {
		ctx, err := source.LoadHeight(int64(i + 1))
		require.NoError(t, err)
		require.Equal(t, expected, string(ctx.KVStore(kvKey).Get([]byte("key"))))
		require.NotNil(t, ctx.MultiStore().GetObjKVStore(objectKey))
		require.NotNil(t, ctx.Logger())
	}
	_, err := source.LoadHeight(3)
	require.Error(t, err)
}

func TestMountStoresRejectsNilKeysBeforeMounting(t *testing.T) {
	for _, key := range []storetypes.StoreKey{
		nil, (*storetypes.KVStoreKey)(nil), (*storetypes.TransientStoreKey)(nil),
		(*storetypes.MemoryStoreKey)(nil), (*storetypes.ObjectStoreKey)(nil),
	} {
		// A nil multistore would panic if mounting started before validation.
		source := Source{}
		err := source.MountStores(storeKeyProvider{[]storetypes.StoreKey{
			storetypes.NewKVStoreKey("valid"), key,
		}})
		require.Error(t, err)
	}
}

func TestParseConfigUsesNodeHome(t *testing.T) {
	home := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(home, "config"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(home, "config", "config.toml"),
		[]byte("moniker = \"vvtx-indexer\"\ndb_dir = \"custom-data\"\n"), 0600))
	config, err := parseConfig(home)
	require.NoError(t, err)
	require.Equal(t, "vvtx-indexer", config.Moniker)
	require.Equal(t, filepath.Join(home, "custom-data"), config.DBDir())
}

func TestParseConfigRejectsMissingOrInvalidConfig(t *testing.T) {
	home := t.TempDir()
	_, err := parseConfig(home)
	require.Error(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(home, "config"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(home, "config", "config.toml"), []byte("invalid = ["), 0600))
	_, err = parseConfig(home)
	require.Error(t, err)
}
