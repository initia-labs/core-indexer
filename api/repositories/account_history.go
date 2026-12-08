package repositories

import (
	"context"

	"github.com/initia-labs/core-indexer/api/dto"
	"github.com/initia-labs/core-indexer/pkg/db"
)

// GetAccountTxHistory reads one extra row to determine whether history continues.
func (r *AccountRepository) GetAccountTxHistory(ctx context.Context, address string, cursor dto.TxHistoryCursor) ([]dto.AccountTxHistoryRow, int64, error) {
	if cursor.TransactionID == "" {
		height, err := db.GetLatestInformativeBlockHeight(ctx, r.db)
		if err != nil {
			return nil, 0, err
		}
		cursor.EndHeight = height
	}
	rows := make([]dto.AccountTxHistoryRow, 0)
	query := r.db.WithContext(ctx).
		Table("account_transactions AS a").
		Select("a.transaction_id, a.block_height, t.block_index").
		Joins("JOIN transactions AS t ON t.id = a.transaction_id").
		Where("a.account_id = ? AND a.block_height <= ?", address, cursor.EndHeight)
	if cursor.TransactionID != "" {
		// Keep the height bound explicit so the account/height index can seek
		// past earlier blocks before joining transactions for their block_index.
		query = query.Where("a.block_height >= ?", cursor.BlockHeight).
			Where("(a.block_height, t.block_index, a.transaction_id) > (?, ?, ?)",
				cursor.BlockHeight, cursor.BlockIndex, cursor.TransactionID)
	}
	err := query.Order("a.block_height ASC, t.block_index ASC, a.transaction_id ASC").
		Limit(dto.TxHistoryBatchSize + 1).Scan(&rows).Error
	return rows, cursor.EndHeight, err
}
