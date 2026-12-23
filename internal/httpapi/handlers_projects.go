package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Munna-Git/firewebhook/internal/app"
	"github.com/Munna-Git/firewebhook/internal/domain"
)

func (a *api) listProjects(c *gin.Context) {
	page, ok := parsePage(c)
	if !ok {
		return
	}
	items, err := a.projects.List(c.Request.Context(), c.GetString(userIDKey), page.AfterID, page.Limit+1)
	if err != nil {
		a.fail(c, err)
		return
	}
	items, next := paginate(items, page.Limit, func(p domain.Project) string { return p.ID })

	out := make([]projectDTO, len(items))
	for i, p := range items {
		out[i] = toProjectDTO(p)
	}
	c.JSON(http.StatusOK, listDTO[projectDTO]{Data: out, NextCursor: next})
}

type createProjectRequest struct {
	Name     string            `json:"name"`
	Settings *settingsPatchDTO `json:"settings"`
}

func (a *api) createProject(c *gin.Context) {
	var req createProjectRequest
	if !decodeJSON(c, &req) {
		return
	}
	p, err := a.projects.Create(c.Request.Context(), c.GetString(userIDKey), req.Name, req.Settings.toApp())
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, toProjectDTO(*p))
}

func (a *api) getProject(c *gin.Context) {
	p, err := a.projects.Get(c.Request.Context(), c.GetString(userIDKey), c.Param("project_id"))
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, toProjectDTO(*p))
}

type updateProjectRequest struct {
	Name     *string           `json:"name"`
	Settings *settingsPatchDTO `json:"settings"`
}

func (a *api) updateProject(c *gin.Context) {
	var req updateProjectRequest
	if !decodeJSON(c, &req) {
		return
	}
	p, err := a.projects.Update(c.Request.Context(), c.GetString(userIDKey), c.Param("project_id"),
		app.ProjectPatch{Name: req.Name, Settings: req.Settings.toApp()})
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, toProjectDTO(*p))
}
