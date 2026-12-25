package main

import (
	"flag"
	"fmt"
	"log"

	"github.com/iterate-daily/feature-flag/pkg/config"
	"github.com/iterate-daily/feature-flag/pkg/dao"
	"github.com/iterate-daily/feature-flag/pkg/handler"
	"github.com/iterate-daily/feature-flag/pkg/logger"

	"github.com/gin-gonic/gin"
)

func main() {
	workDir := flag.String("work_dir", "", "path of work directory")
	configPath := flag.String("config_file", "", "path of config file")
	flag.Parse()
	err := config.LoadConfig(*workDir, *configPath)
	if err != nil {
		log.Fatal(err)
	}

	h, err := handler.NewHandler(dao.NewDao())
	if err != nil {
		logger.Logger.Fatalf("load features from the database failed: %v", err)
	}
	gin.SetMode(gin.ReleaseMode)
	r := gin.Default()
	h.RegisterRoutes(r)
	if err := r.Run(fmt.Sprintf("0.0.0.0:%d", config.GlobalConfig.FeatureFlag.Port)); err != nil {
		logger.Logger.Fatalf("http server failed: %v", err)
	}
}
