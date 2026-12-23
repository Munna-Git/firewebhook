package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Munna-Git/firewebhook/internal/domain"
)

func (a *api) listAPIKeys(c *gin.Context) {
	page, ok := parsePage(c)
	if !ok {
		return
	}
	items, err := a.apiKeys.List(c.Request.Context(), c.GetString(userIDKey), c.Param("project_id"), page.AfterID, page.Limit+1)
	if err != nil {
		a.fail(c, err)
		return
	}
	items, next := paginate(items, page.Limit, func(k domain.APIKey) string { return k.ID })

	out := make([]apiKeyDTO, len(items))
	for i, k := range items {
		out[i] = toAPIKeyDTO(k)
	}
	c.JSON(http.StatusOK, listDTO[apiKeyDTO]{Data: out, NextCursor: next})
}

type createAPIKeyRequest struct {
	Name string `json:"name"`
}

func (a *api) createAPIKey(c *gin.Context) {
	var req createAPIKeyRequest
	if !decodeJSON(c, &req) {
		return
	}
	k, raw, err := a.apiKeys.Create(c.Request.Context(), c.GetString(userIDKey), c.Param("project_id"), req.Name)
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, apiKeyCreatedDTO{apiKeyDTO: toAPIKeyDTO(*k), Key: raw})
}

func (a *api) revokeAPIKey(c *gin.Context) {
	err := a.apiKeys.Revoke(c.Request.Context(), c.GetString(userIDKey), c.Param("project_id"), c.Param("api_key_id"))
	if err != nil {
		a.fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
