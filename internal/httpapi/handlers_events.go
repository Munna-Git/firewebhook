package httpapi

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Munna-Git/firewebhook/internal/domain"
)

type createEventRequest struct {
	EventType string          `json:"event_type"`
	Payload   json.RawMessage `json:"payload"`
}

// createEvent stores an event and schedules its deliveries. 202 means the
// event is durably stored and delivery is scheduled, not that anything has
// reached an endpoint yet. A repeated Idempotency-Key returns 200 with the
// original event.
func (a *api) createEvent(c *gin.Context) {
	var req createEventRequest
	if !decodeJSON(c, &req) {
		return
	}
	res, err := a.events.Ingest(c.Request.Context(), c.GetString(projectIDKey),
		c.GetHeader("Idempotency-Key"), req.EventType, req.Payload)
	if err != nil {
		a.fail(c, err)
		return
	}
	a.metrics.EventIngested(res.Duplicate)
	status := http.StatusAccepted
	if res.Duplicate {
		status = http.StatusOK
	}
	c.JSON(status, eventAcceptedDTO{eventDTO: toEventDTO(res.Event), DeliveriesCreated: res.DeliveriesCreated})
}

func (a *api) listEvents(c *gin.Context) {
	page, ok := parsePage(c)
	if !ok {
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
	filter := domain.EventFilter{EventType: c.Query("event_type"), CreatedAfter: after, CreatedBefore: before}

	items, err := a.events.List(c.Request.Context(), c.GetString(projectIDKey), filter, page.AfterID, page.Limit+1)
	if err != nil {
		a.fail(c, err)
		return
	}
	items, next := paginate(items, page.Limit, func(e domain.Event) string { return e.ID })

	out := make([]eventDTO, len(items))
	for i, e := range items {
		out[i] = toEventDTO(e)
	}
	c.JSON(http.StatusOK, listDTO[eventDTO]{Data: out, NextCursor: next})
}

func (a *api) getEvent(c *gin.Context) {
	e, err := a.events.Get(c.Request.Context(), c.GetString(projectIDKey), c.Param("event_id"))
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, toEventDTO(*e))
}

func (a *api) replayEvent(c *gin.Context) {
	id := c.Param("event_id")
	n, err := a.events.Replay(c.Request.Context(), c.GetString(projectIDKey), c.GetString(actorKey), id)
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"event_id": id, "deliveries_created": n})
}

func (a *api) sendTestEvent(c *gin.Context) {
	d, err := a.events.SendTest(c.Request.Context(), c.GetString(projectIDKey), c.GetString(actorKey), c.Param("endpoint_id"))
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(http.StatusAccepted, toDeliveryDTO(*d))
}

// parseTimeQuery reads an optional RFC 3339 query parameter. On a malformed
// value it writes a 400 and returns false.
func parseTimeQuery(c *gin.Context, name string) (*time.Time, bool) {
	raw := c.Query(name)
	if raw == "" {
		return nil, true
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		writeError(c, http.StatusBadRequest, "invalid_timestamp", name+" must be an RFC 3339 timestamp, for example 2026-01-02T15:04:05Z.")
		return nil, false
	}
	return &t, true
}
