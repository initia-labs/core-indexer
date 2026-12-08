package services

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"gocloud.dev/blob"
	"gocloud.dev/blob/memblob"

	"github.com/initia-labs/core-indexer/api/dto"
	"github.com/initia-labs/core-indexer/api/repositories"
)

func TestHistoryCacheKeepsExactHeightSeparateFromLatest(t *testing.T) {
	ctx := context.Background()
	bucket := memblob.OpenBucket(nil)
	t.Cleanup(func() { require.NoError(t, bucket.Close()) })
	require.NoError(t, bucket.WriteAll(ctx, "ABC/10", []byte(`{"tx_response":{"height":"10"}}`), nil))
	require.NoError(t, bucket.WriteAll(ctx, "ABC/20", []byte(`{"tx_response":{"height":"20"}}`), nil))
	manager := NewGCSManagerWithConfig(repositories.NewTxRepository(nil, []*blob.Bucket{bucket}, 0), 1024, 2)
	latest, err := manager.QueryTxs(ctx, []string{"ABC"})
	require.NoError(t, err)
	require.Equal(t, "20", latest[0].TxResponse.Height)
	history, err := manager.QueryTxsByID(ctx, []string{"ABC/10"})
	require.NoError(t, err)
	require.Equal(t, "10", history[0].TxResponse.Height)
	require.NoError(t, bucket.Delete(ctx, "ABC/10"))
	history, err = manager.QueryTxsByID(ctx, []string{"ABC/10"})
	require.NoError(t, err)
	require.Equal(t, "10", history[0].TxResponse.Height)
	latest, err = manager.QueryTxs(ctx, []string{"ABC"})
	require.NoError(t, err)
	require.Equal(t, "20", latest[0].TxResponse.Height)
}

type outOfOrderHistoryRepo struct {
	repositories.TxRepositoryI
	secondDone chan struct{}
}

func (r *outOfOrderHistoryRepo) GetTxByID(ctx context.Context, id string) (*dto.TxByHashResponse, error) {
	if id == "first/10" {
		select {
		case <-r.secondDone:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	} else {
		close(r.secondDone)
	}
	return &dto.TxByHashResponse{TxResponse: dto.TxResponse{TxHash: id}}, nil
}

func TestHistoryConcurrentReadsPreserveQueryOrder(t *testing.T) {
	manager := NewGCSManagerWithConfig(&outOfOrderHistoryRepo{secondDone: make(chan struct{})}, 0, 2)
	txs, err := manager.QueryTxsByID(context.Background(), []string{"first/10", "second/10"})
	require.NoError(t, err)
	require.Equal(t, "first/10", txs[0].TxResponse.TxHash)
	require.Equal(t, "second/10", txs[1].TxResponse.TxHash)
}
