package collections

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func RegisterRoutes(r *gin.RouterGroup, db *gorm.DB) {
	h := NewHandler(db)

	g := r.Group("/collections")
	{
		g.GET("", h.FindAll)
		g.POST("", h.Create)
		g.PATCH("/:id", h.Rename)
		g.DELETE("/:id", h.Remove)
	}

	items := r.Group("/collection-items")
	{
		items.GET("", h.FindItems)
		items.POST("", h.CreateItem)
		items.PATCH("/:id", h.MoveItem)
		items.DELETE("/:id", h.RemoveItem)
	}
}
