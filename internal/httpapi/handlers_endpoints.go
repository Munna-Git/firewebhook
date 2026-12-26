package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Munna-Git/firewebhook/internal/app"
	"github.com/Munna-Git/firewebhook/internal/domain"
)

func (a *api) listEndpoints(c *gin.Context) {
	page, ok := parsePage(c)
	if !ok {
		return
	}
	status := domain.EndpointStatus(c.Query("status"))
	if status != "" && status != domain.EndpointActive && status != domain.EndpointDisabled {
		writeError(c, http.StatusBadRequest, "invalid_status", "status must be active or disabled.")
		return
	}
	items, err := a.endpoints.List(c.Request.Context(), c.GetString(projectIDKey), status, page.AfterID, page.Limit+1)
	if err != nil {
		a.fail(c, err)
		return
	}
	items, next := paginate(items, page.Limit, func(e domain.Endpoint) string { return e.ID })

	out := make([]endpointDTO, len(items))
	for i, e := range items {
		out[i] = toEndpointDTO(e)
	}
	c.JSON(http.StatusOK, listDTO[endpointDTO]{Data: out, NextCursor: next})
}

type createEndpointRequest struct {
	URL         string   `json:"url"`
	Description string   `json:"description"`
	EventTypes  []string `json:"event_types"`
}

func (a *api) createEndpoint(c *gin.Context) {
	var req createEndpointRequest
	if !decodeJSON(c, &req) {
		return
	}
	e, secret, err := a.endpoints.Create(c.Request.Context(), c.GetString(projectIDKey), c.GetString(actorKey),
		app.EndpointInput{URL: req.URL, Description: req.Description, EventTypes: req.EventTypes})
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, endpointWithSecretDTO{endpointDTO: toEndpointDTO(*e), Secret: toSecretDTO(*secret)})
}

func (a *api) getEndpoint(c *gin.Context) {
	e, err := a.endpoints.Get(c.Request.Context(), c.GetString(projectIDKey), c.Param("endpoint_id"))
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, toEndpointDTO(*e))
}

type updateEndpointRequest struct {
	URL         *string                `json:"url"`
	Description *string                `json:"description"`
	EventTypes  *[]string              `json:"event_types"`
	Status      *domain.EndpointStatus `json:"status"`
}

func (a *api) updateEndpoint(c *gin.Context) {
	var req updateEndpointRequest
	if !decodeJSON(c, &req) {
		return
	}
	e, err := a.endpoints.Update(c.Request.Context(), c.GetString(projectIDKey), c.GetString(actorKey), c.Param("endpoint_id"),
		app.EndpointPatch{URL: req.URL, Description: req.Description, EventTypes: req.EventTypes, Status: req.Status})
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, toEndpointDTO(*e))
}

func (a *api) deleteEndpoint(c *gin.Context) {
	err := a.endpoints.Delete(c.Request.Context(), c.GetString(projectIDKey), c.GetString(actorKey), c.Param("endpoint_id"))
	if err != nil {
		a.fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (a *api) getEndpointSecrets(c *gin.Context) {
	secrets, err := a.endpoints.Secrets(c.Request.Context(), c.GetString(projectIDKey), c.GetString(actorKey), c.Param("endpoint_id"))
	if err != nil {
		a.fail(c, err)
		return
	}
	out := make([]secretDTO, len(secrets))
	for i, s := range secrets {
		out[i] = toSecretDTO(s)
	}
	c.JSON(http.StatusOK, gin.H{"secrets": out})
}

type rotateSecretRequest struct {
	GracePeriodSeconds *int `json:"grace_period_seconds"`
}

func (a *api) rotateEndpointSecret(c *gin.Context) {
	var req rotateSecretRequest
	if !decodeOptionalJSON(c, &req) {
		return
	}
	secret, prevExpiry, err := a.endpoints.Rotate(c.Request.Context(), c.GetString(projectIDKey), c.GetString(actorKey),
		c.Param("endpoint_id"), req.GracePeriodSeconds)
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"secret":                     toSecretDTO(*secret),
		"previous_secret_expires_at": utc(prevExpiry),
	})
}
