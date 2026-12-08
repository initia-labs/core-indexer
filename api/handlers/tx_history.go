package handlers

import (
	"github.com/gofiber/fiber/v2"

	"github.com/initia-labs/core-indexer/api/apperror"
	"github.com/initia-labs/core-indexer/api/dto"
	"github.com/initia-labs/core-indexer/pkg/parser"
)

// GetAccountTxHistory godoc
//
// @Summary Get related account transaction history
// @Description Start without query parameters, then follow cursor. The server captures the current informative height on the first request and preserves it in the cursor. Returns up to 100 related transactions oldest-first; next_cursor is null when complete. Unavailable transaction responses fail the request and can be retried.
// @Tags Transaction
// @Produce json
// @Param accountAddress path string true "Related account address"
// @Param cursor query string false "Continuation cursor returned by the previous response"
// @Success 200 {object} dto.TxHistoryResponse
// @Failure 400 {object} apperror.Response
// @Failure 500 {object} apperror.Response
// @Router /indexer/tx/v1/txs/by_account/{accountAddress}/history [get]
func (h *TxHandler) GetAccountTxHistory(c *fiber.Ctx) error {
	cursor, err := dto.ParseTxHistoryCursor(c.Query("cursor"))
	if err != nil {
		return apperror.HandleErrorResponse(c, err)
	}
	address, err := parser.AccAddressFromString(c.Params("accountAddress"))
	if err != nil {
		return apperror.HandleErrorResponse(c, apperror.NewValidationError("invalid account address"))
	}
	response, err := h.service.GetAccountTxHistory(c.UserContext(), address.String(), cursor)
	if err != nil {
		return apperror.HandleErrorResponse(c, err)
	}
	return c.JSON(response)
}
