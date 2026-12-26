package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Munna-Git/firewebhook/internal/domain"
)

func (a *api) listDeliveries(c *gin.Context) {
	page, ok := parsePage(c)
	if !ok {
		return
	}
	status := domain.DeliveryStatus(c.Query("status"))
	if status != "" && !status.Valid() {
		writeError(c, http.StatusBadRequest, "invalid_status", "status must be pending, in_flight, succeeded or dead.")
		return
	}
	after, ok := parseTimeQuery(c, "created_after")
	if !ok {
		return
	}
	before, ok := parseTimeQuery(c, "created_before")
	if !ok {
		return
	}
	filter := domain.DeliveryFilter{
		Status: status, EndpointID: c.Query("endpoint_id"), EventID: c.Query("event_id"),
		CreatedAfter: after, CreatedBefore: before,
	}

	items, err := a.deliveries.List(c.Request.Context(), c.GetString(projectIDKey), filter, page.AfterID, page.Limit+1)
	if err != nil {
		a.fail(c, err)
		return
	}
	items, next := paginate(items, page.Limit, func(d domain.Delivery) string { return d.ID })

	out := make([]deliveryDTO, len(items))
	for i, d := range items {
		out[i] = toDeliveryDTO(d)
	}
	c.JSON(http.StatusOK, listDTO[deliveryDTO]{Data: out, NextCursor: next})
}

func (a *api) getDelivery(c *gin.Context) {
	d, err := a.deliveries.Get(c.Request.Context(), c.GetString(projectIDKey), c.Param("delivery_id"))
	if err != nil {
		a.fail(c, err)
		return
	}
	attempts := make([]attemptDTO, len(d.Attempts))
	for i, at := range d.Attempts {
		attempts[i] = toAttemptDTO(at)
	}
	c.JSON(http.StatusOK, deliveryDetailDTO{deliveryDTO: toDeliveryDTO(d.Delivery), Attempts: attempts})
}

func (a *api) replayDelivery(c *gin.Context) {
	d, err := a.deliveries.Replay(c.Request.Context(), c.GetString(projectIDKey), c.GetString(actorKey), c.Param("delivery_id"))
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(http.StatusAccepted, toDeliveryDTO(*d))
}
