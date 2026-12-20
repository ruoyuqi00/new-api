package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-gonic/gin"
)

func SetMusicRouter(router *gin.Engine) {
	submissions := router.Group("/v1", middleware.RouteTag("relay"), middleware.TokenAuth(), middleware.Distribute())
	submissions.POST("/music", controller.RelayMusic)
	submissions.POST("/music/quote", controller.MusicQuote)
	submissions.POST("/audio/voices", controller.RegisterMusicVoice)
	queries := router.Group("/v1/music", middleware.RouteTag("relay"), middleware.TokenAuthReadOnly())
	queries.GET("/:task_id", controller.MusicTask)
	content := router.Group("/v1/music", middleware.RouteTag("relay"), middleware.TokenOrUserReadOnlyAuth())
	content.GET("/:task_id/content/:index", controller.MusicContent)
	content.HEAD("/:task_id/content/:index", controller.MusicContent)
}
