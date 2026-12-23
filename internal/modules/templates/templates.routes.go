package templates

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func RegisterRoutes(r *gin.RouterGroup, db *gorm.DB) {
	h := NewHandler(db)

	g := r.Group("/templates")
	{
		g.GET("", h.FindAll)
		g.POST("", h.Create)
		g.POST("/:id/notes", h.Use)
		g.DELETE("/:id", h.Remove)
	}
}
