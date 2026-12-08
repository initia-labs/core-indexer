package repositories

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"gocloud.dev/blob"
	"gocloud.dev/blob/memblob"
)

func TestGetTxByIDUsesExactHeightAndBucketOrder(t *testing.T) {
	ctx := context.Background()
	current, old := memblob.OpenBucket(nil), memblob.OpenBucket(nil)
	t.Cleanup(func() { require.NoError(t, current.Close()); require.NoError(t, old.Close()) })
	repo := NewTxRepository(nil, []*blob.Bucket{current, old}, 0)
	require.NoError(t, old.WriteAll(ctx, "ABC/10", []byte(`{"height":"10","txhash":"ABC","memo":"legacy","tx":{"body":{"memo":"old"}}}`), nil))
	require.NoError(t, current.WriteAll(ctx, "ABC/20", []byte(`{"tx_response":{"height":"20","txhash":"ABC"}}`), nil))

	tx, err := repo.GetTxByID(ctx, "ABC/10")
	require.NoError(t, err)
	require.Equal(t, "10", tx.TxResponse.Height)
	require.Equal(t, "old", tx.Tx.Body.Memo)
	// The old hash endpoint still chooses the latest height across buckets.
	latest, err := repo.GetTxByHash(ctx, "abc")
	require.NoError(t, err)
	require.Equal(t, "20", latest.TxResponse.Height)

	require.NoError(t, current.WriteAll(ctx, "ABC/10", []byte(`{"tx_response":{"height":"10","txhash":"ABC","raw_log":"current"}}`), nil))
	tx, err = repo.GetTxByID(ctx, "ABC/10")
	require.NoError(t, err)
	require.Equal(t, "current", tx.TxResponse.RawLog)
	_, err = repo.GetTxByID(ctx, "ABC/11")
	require.Error(t, err)
	// A broken current copy must fail rather than silently selecting an old one.
	require.NoError(t, current.WriteAll(ctx, "ABC/10", []byte(`invalid json`), nil))
	_, err = repo.GetTxByID(ctx, "ABC/10")
	require.Error(t, err)
}
