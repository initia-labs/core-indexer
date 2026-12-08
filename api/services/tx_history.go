package services

import (
	"context"

	"github.com/initia-labs/core-indexer/api/dto"
)

func (s *txService) GetAccountTxHistory(ctx context.Context, address string, cursor dto.TxHistoryCursor) (*dto.TxHistoryResponse, error) {
	rows, endHeight, err := s.accountRepo.GetAccountTxHistory(ctx, address, cursor)
	if err != nil {
		return nil, err
	}
	hasMore := len(rows) > dto.TxHistoryBatchSize
	if hasMore {
		rows = rows[:dto.TxHistoryBatchSize]
	}
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.TransactionID
	}
	txs, err := s.gcsManager.QueryTxsByID(ctx, ids)
	if err != nil {
		return nil, err
	}
	response := &dto.TxHistoryResponse{Txs: make([]dto.TxResponse, len(txs))}
	for i, tx := range txs {
		response.Txs[i] = tx.TxResponse
	}
	if hasMore {
		cursor.EndHeight = endHeight
		last := rows[len(rows)-1]
		cursor.BlockHeight = last.BlockHeight
		cursor.BlockIndex = last.BlockIndex
		cursor.TransactionID = last.TransactionID
		next, err := cursor.Encode()
		if err != nil {
			return nil, err
		}
		response.NextCursor = &next
	}
	return response, nil
}
