package routes

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/require"
	"gocloud.dev/blob"
	"gocloud.dev/blob/memblob"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/initia-labs/core-indexer/api/config"
	"github.com/initia-labs/core-indexer/api/dto"
	"github.com/initia-labs/core-indexer/api/repositories"
	"github.com/initia-labs/core-indexer/pkg/parser"
)

func historyApp(t *testing.T) (*fiber.App, *gorm.DB, *blob.Bucket) {
	t.Helper()
	conn, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "history.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := conn.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	// Only the columns used by the history query are needed. The sender is
	// deliberately different from the related account in the fixtures.
	for _, statement := range []string{
		`CREATE TABLE transactions (id TEXT PRIMARY KEY, block_index INTEGER NOT NULL, sender TEXT)`,
		`CREATE TABLE account_transactions (transaction_id TEXT, account_id TEXT, block_height BIGINT, PRIMARY KEY (transaction_id, account_id))`,
		`CREATE INDEX account_height ON account_transactions (account_id, block_height DESC)`,
		`CREATE TABLE tracking (chain_id TEXT PRIMARY KEY, latest_informative_block_height BIGINT)`,
		`INSERT INTO tracking VALUES ('test', 11)`,
	} {
		require.NoError(t, conn.Exec(statement).Error)
	}
	bucket := memblob.OpenBucket(nil)
	t.Cleanup(func() { require.NoError(t, bucket.Close()) })
	cfg := &config.Config{}
	cfg.Storage.TxMaxWorkers = 4
	app := fiber.New()
	SetupTxRoutes(app, repositories.NewTxRepository(conn, []*blob.Bucket{bucket}, 0), repositories.NewAccountRepository(conn, 0), cfg)
	return app, conn, bucket
}

func addHistoryTx(t *testing.T, conn *gorm.DB, bucket *blob.Bucket, address string, number, height, index int) string {
	t.Helper()
	hash := fmt.Sprintf("%064X", number)
	id := fmt.Sprintf("%s/%d", hash, height)
	require.NoError(t, conn.Exec("INSERT INTO transactions VALUES (?, ?, ?)", id, index, "another-sender").Error)
	require.NoError(t, conn.Exec("INSERT INTO account_transactions VALUES (?, ?, ?)", id, address, height).Error)
	data := []byte(fmt.Sprintf(`{"tx_response":{"height":"%d","txhash":"%s"}}`, height, hash))
	require.NoError(t, bucket.WriteAll(context.Background(), id, data, nil))
	return hash
}

func TestAccountHistoryReplay(t *testing.T) {
	app, conn, bucket := historyApp(t)
	address, err := parser.AccAddressFromString("0x1")
	require.NoError(t, err)
	want := make([]string, 225)
	// Reverse insertion order and tied block indexes exercise deterministic
	// continuation inside a block, including legacy default block_index rows.
	for i := len(want) - 1; i >= 0; i-- {
		want[i] = addHistoryTx(t, conn, bucket, address.String(), i, 10+i/120, (i%120)/3)
	}
	addHistoryTx(t, conn, bucket, address.String(), 1000, 12, 0) // beyond cutoff
	addHistoryTx(t, conn, bucket, "another-account", 1001, 10, 0)

	var got []string
	query := ""
	for pageNumber, size := range []int{100, 100, 25} {
		res, err := app.Test(httptest.NewRequest("GET", "/indexer/tx/v1/txs/by_account/0x1/history"+query, nil))
		require.NoError(t, err)
		require.Equal(t, 200, res.StatusCode)
		var page dto.TxHistoryResponse
		require.NoError(t, json.NewDecoder(res.Body).Decode(&page))
		res.Body.Close()
		require.Len(t, page.Txs, size)
		for _, tx := range page.Txs {
			got = append(got, tx.TxHash)
		}
		if pageNumber == 2 {
			require.Nil(t, page.NextCursor)
		} else {
			require.NotNil(t, page.NextCursor)
			query = "?cursor=" + *page.NextCursor
			// Indexing can advance during replay, but the cursor must keep the
			// original checkpoint and exclude the already-present block 12.
			require.NoError(t, conn.Exec("UPDATE tracking SET latest_informative_block_height = 12").Error)
		}
	}
	require.Equal(t, want, got)
}

func TestAccountHistoryFinalAndEmptyBatches(t *testing.T) {
	app, conn, bucket := historyApp(t)
	address, err := parser.AccAddressFromString("0x1")
	require.NoError(t, err)
	for i := 0; i < dto.TxHistoryBatchSize; i++ {
		addHistoryTx(t, conn, bucket, address.String(), i, 10, i)
	}
	for _, tc := range []struct {
		address string
		count   int
	}{{"0x1", dto.TxHistoryBatchSize}, {"0x2", 0}} {
		res, err := app.Test(httptest.NewRequest("GET", "/indexer/tx/v1/txs/by_account/"+tc.address+"/history", nil))
		require.NoError(t, err)
		require.Equal(t, 200, res.StatusCode)
		var body map[string]json.RawMessage
		require.NoError(t, json.NewDecoder(res.Body).Decode(&body))
		res.Body.Close()
		require.Equal(t, "null", string(body["next_cursor"]))
		var txs []dto.TxResponse
		require.NoError(t, json.Unmarshal(body["txs"], &txs))
		require.NotNil(t, txs)
		require.Len(t, txs, tc.count)
	}
}

func TestAccountHistoryInvalidRequests(t *testing.T) {
	// Nil repositories ensure invalid input is rejected before any query.
	app := fiber.New()
	SetupTxRoutes(app, nil, nil, &config.Config{})
	invalidPosition, err := (dto.TxHistoryCursor{EndHeight: 9, BlockHeight: 10, TransactionID: "ABC/10"}).Encode()
	require.NoError(t, err)
	for _, suffix := range []string{
		"0x1/history?cursor=invalid", "0x1/history?cursor=e30",
		"0x1/history?cursor=" + invalidPosition,
		"invalid-address/history",
	} {
		t.Run(suffix, func(t *testing.T) {
			res, err := app.Test(httptest.NewRequest("GET", "/indexer/tx/v1/txs/by_account/"+suffix, nil))
			require.NoError(t, err)
			res.Body.Close()
			require.Equal(t, 400, res.StatusCode)
		})
	}
}

type legacyHistoryAccountRepo struct {
	repositories.AccountRepositoryI
	pagination dto.PaginationQuery
}

func (r *legacyHistoryAccountRepo) GetAccountTxs(p dto.PaginationQuery, address, search string, a, b, c, d, e, f, g bool, signer *bool) ([]dto.AccountTxModel, int64, error) {
	r.pagination = p
	return []dto.AccountTxModel{}, 100, nil
}

func TestHistoryRoutePreservesLegacyAccountPagination(t *testing.T) {
	app := fiber.New()
	repo := &legacyHistoryAccountRepo{}
	// An empty concrete transaction repository supplies the bound lookup method;
	// no storage call is made for the empty legacy page.
	SetupTxRoutes(app, repositories.NewTxRepository(nil, nil, 0), repo, &config.Config{})
	res, err := app.Test(httptest.NewRequest("GET", "/indexer/tx/v1/txs/by_account/0x1?pagination.offset=10&pagination.limit=5", nil))
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, 200, res.StatusCode)
	require.Equal(t, dto.PaginationQuery{Limit: 5, Offset: 10, Reverse: true, CountTotal: true}, repo.pagination)
	var body dto.TxsResponse
	require.NoError(t, json.NewDecoder(res.Body).Decode(&body))
	require.Equal(t, "100", body.Pagination.Total)
	require.NotNil(t, body.Pagination.NextKey)
	require.Equal(t, "MTU=", *body.Pagination.NextKey)
	// Existing offset validation still applies only to the legacy endpoint.
	res2, err := app.Test(httptest.NewRequest("GET", "/indexer/tx/v1/txs/by_account/0x1?pagination.offset=10001", nil))
	require.NoError(t, err)
	res2.Body.Close()
	require.Equal(t, 400, res2.StatusCode)
}

func TestAccountHistoryMissingResponseFailsBatch(t *testing.T) {
	app, conn, bucket := historyApp(t)
	address, err := parser.AccAddressFromString("0x1")
	require.NoError(t, err)
	hash := addHistoryTx(t, conn, bucket, address.String(), 1, 10, 0)
	require.NoError(t, bucket.Delete(context.Background(), hash+"/10"))
	res, err := app.Test(httptest.NewRequest("GET", "/indexer/tx/v1/txs/by_account/0x1/history", nil), 15000)
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, 500, res.StatusCode)
	var body map[string]any
	require.NoError(t, json.NewDecoder(res.Body).Decode(&body))
	require.NotContains(t, body, "next_cursor")
	require.NotContains(t, body, "txs")
}

func TestAccountHistoryCursorBeyondLegacyOffsetCap(t *testing.T) {
	app, conn, bucket := historyApp(t)
	address, err := parser.AccAddressFromString("0x1")
	require.NoError(t, err)
	// A recursive CTE supplies 10,001 earlier account links. Their response
	// files are absent, so touching earlier pages would also fail this request.
	require.NoError(t, conn.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 10001)
		INSERT INTO transactions SELECT printf('%064X/%d', i, i), 0, 'another-sender' FROM n`).Error)
	require.NoError(t, conn.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 10001)
		INSERT INTO account_transactions SELECT printf('%064X/%d', i, i), ?, i FROM n`, address.String()).Error)
	hash := addHistoryTx(t, conn, bucket, address.String(), 10002, 10002, 0)
	require.NoError(t, conn.Exec("DROP TABLE tracking").Error)
	cursor, err := (dto.TxHistoryCursor{EndHeight: 10002, BlockHeight: 10001, TransactionID: fmt.Sprintf("%064X/10001", 10001)}).Encode()
	require.NoError(t, err)
	res, err := app.Test(httptest.NewRequest("GET", "/indexer/tx/v1/txs/by_account/0x1/history?cursor="+cursor, nil))
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, 200, res.StatusCode)
	var page dto.TxHistoryResponse
	require.NoError(t, json.NewDecoder(res.Body).Decode(&page))
	require.Len(t, page.Txs, 1)
	require.Equal(t, hash, page.Txs[0].TxHash)
	require.Nil(t, page.NextCursor)
}

func TestAccountHistoryInitialCheckpoint(t *testing.T) {
	for _, tc := range []struct {
		name      string
		statement string
		status    int
	}{
		{"no indexed blocks", "UPDATE tracking SET latest_informative_block_height = 0", 200},
		{"checkpoint read fails", "DROP TABLE tracking", 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, conn, bucket := historyApp(t)
			address, err := parser.AccAddressFromString("0x1")
			require.NoError(t, err)
			addHistoryTx(t, conn, bucket, address.String(), 1, 1, 0)
			require.NoError(t, conn.Exec(tc.statement).Error)
			res, err := app.Test(httptest.NewRequest("GET", "/indexer/tx/v1/txs/by_account/0x1/history", nil))
			require.NoError(t, err)
			defer res.Body.Close()
			require.Equal(t, tc.status, res.StatusCode)
			var body map[string]json.RawMessage
			require.NoError(t, json.NewDecoder(res.Body).Decode(&body))
			if tc.status == 200 {
				require.JSONEq(t, "[]", string(body["txs"]))
				require.Equal(t, "null", string(body["next_cursor"]))
			} else {
				require.NotContains(t, body, "txs")
				require.NotContains(t, body, "next_cursor")
			}
		})
	}
}
