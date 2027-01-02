package logger

import (
	"os"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
)

// CloseLogFile releases the last rotation before the log directory is removed.
func CloseLogFile() error {
	setupLogLock.Lock()
	defer setupLogLock.Unlock()
	common.LogWriterMu.Lock()
	defer common.LogWriterMu.Unlock()
	currentLogPathMu.Lock()
	defer currentLogPathMu.Unlock()
	if currentLogFile == nil {
		return nil
	}
	fd := currentLogFile
	currentLogFile, currentLogPath = nil, ""
	gin.DefaultWriter, gin.DefaultErrorWriter = os.Stdout, os.Stderr
	return fd.Close()
}
