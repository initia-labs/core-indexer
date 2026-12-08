package dto

import (
	"encoding/base64"
	"encoding/json"
	"strconv"

	"github.com/initia-labs/core-indexer/api/apperror"
)

const TxHistoryBatchSize = 100

// TxHistoryCursor fixes the upper height and the last returned transaction.
// TransactionID breaks ties for historical rows with a default block_index.
type TxHistoryCursor struct {
	EndHeight     int64  `json:"end_height"`
	BlockHeight   int64  `json:"block_height"`
	BlockIndex    int    `json:"block_index"`
	TransactionID string `json:"transaction_id"`
}

func ParseTxHistoryCursor(endHeight, cursor string) (TxHistoryCursor, error) {
	var result TxHistoryCursor
	if cursor == "" {
		height, err := strconv.ParseInt(endHeight, 10, 64)
		if err != nil || height <= 0 {
			return result, apperror.NewValidationError("end_height must be a positive integer on the first request")
		}
		result.EndHeight = height
		return result, nil
	}
	if endHeight != "" {
		return result, apperror.NewValidationError("send cursor without end_height when continuing history")
	}
	data, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || json.Unmarshal(data, &result) != nil || result.EndHeight <= 0 ||
		result.BlockHeight <= 0 || result.BlockHeight > result.EndHeight ||
		result.BlockIndex < 0 || result.TransactionID == "" {
		return TxHistoryCursor{}, apperror.NewValidationError("invalid history cursor")
	}
	return result, nil
}

func (c TxHistoryCursor) Encode() (string, error) {
	data, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}

type AccountTxHistoryRow struct {
	TransactionID string
	BlockHeight   int64
	BlockIndex    int
}

type TxHistoryResponse struct {
	Txs        []TxResponse `json:"txs"`
	NextCursor *string      `json:"next_cursor"`
}
