package handlers

import (
	"github.com/gofiber/fiber/v2"

	"github.com/initia-labs/core-indexer/api/apperror"
	"github.com/initia-labs/core-indexer/api/dto"
	"github.com/initia-labs/core-indexer/pkg/parser"
)

// GetAccountTxHistory godoc
//
// @Summary Get related account transactions through a fixed height
// @Description Returns up to 100 related transactions oldest-first. Send end_height on the first request, then only cursor. A null next_cursor means the indexed history is exhausted. Indexing and response uploads must be complete through end_height before replay.
// @Tags Transaction
// @Produce json
// @Param accountAddress path string true "Related account address"
// @Param end_height query string false "Inclusive cutoff height; required without cursor"
// @Param cursor query string false "Continuation cursor returned by the previous response"
// @Success 200 {object} dto.TxHistoryResponse
// @Failure 400 {object} apperror.Response
// @Failure 500 {object} apperror.Response
// @Router /indexer/tx/v1/txs/by_account/{accountAddress}/history [get]
func (h *TxHandler) GetAccountTxHistory(c *fiber.Ctx) error {
	cursor, err := dto.ParseTxHistoryCursor(c.Query("end_height"), c.Query("cursor"))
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
