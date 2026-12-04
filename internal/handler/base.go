package handler

// import (
// 	"errors"
// 	"io"
// 	"net/http"
// 	"time"

// 	// "index/internal/errs"
// 	// "index/internal/middleware"
// 	"github.com/aws/smithy-go/middleware"
// 	"github.com/emmanuel43557/Investment-backend/internal/server"
// 	"github.com/gin-gonic/gin"
// 	zerolog "github.com/jackc/pgx-zerolog"
// 	"github.com/newrelic/go-agent/v3/integrations/nrpkgerrors"
// 	"github.com/newrelic/go-agent/v3/newrelic"
// )

// type Handler struct {
// 	server *server.Server
// }

// func NewHandler(s *server.Server) Handler {
// 	return Handler{server: s}
// }

// // Validatable allows custom validation beyond Gin binding tags
// type Validatable interface {
// 	Validate() error
// }

// // HandlerFunc processes a request and returns a response
// type HandlerFunc[Req Validatable, Res any] func(c *gin.Context, req Req) (Res, error)

// // HandlerFuncNoContent processes without returning content
// type HandlerFuncNoContent[Req Validatable] func(c *gin.Context, req Req) error

// func writeError(c *gin.Context, logger zerolog.Logger, err error) {
// 	var httpErr *errs.HTTPError
// 	if errors.As(err, &httpErr) {
// 		c.JSON(httpErr.Status, httpErr)
// 		return
// 	}

// 	logger.Error().Err(err).Msg("unhandled error")
// 	c.JSON(http.StatusInternalServerError, errs.NewInternalServerError())
// }

// // handleRequest is the unified handler with validation, logging, metrics, tracing
// func handleRequest[Req Validatable](
// 	c *gin.Context,
// 	req Req,
// 	handler func(c *gin.Context, req Req) (interface{}, error),
// 	status int,
// ) {
// 	start := time.Now()
// 	method := c.Request.Method
// 	path := c.FullPath()
// 	if path == "" {
// 		path = c.Request.URL.Path
// 	}

// 	// New Relic tracing
// 	txn := newrelic.FromContext(c.Request.Context())
// 	if txn != nil {
// 		txn.AddAttribute("handler.name", path)
// 	}

// 	// Logger from context (set by middleware)
// 	logger := middleware.GetLogger(c).With().
// 		Str("method", method).
// 		Str("path", path).
// 		Logger()

// 	logger.Info().Msg("handling request")

// 	// === GIN VALIDATION ===
// 	// 1. Bind JSON
// 	bindStart := time.Now()
	
// 	if err := c.ShouldBindJSON(&req); err != nil && err != io.EOF {
// 		logger.Error().Err(err).Dur("bind_duration", time.Since(bindStart)).Msg("json binding failed")
// 		if txn != nil {
// 			txn.NoticeError(nrpkgerrors.Wrap(err))
// 		}
// 		writeError(c, logger, errs.ValidationError(err))
// 		return
// 	}

// 	// 2. Custom validation
// 	validationStart := time.Now()
// 	if err := req.Validate(); err != nil {
// 		logger.Error().Err(err).Dur("validation_duration", time.Since(validationStart)).Msg("custom validation failed")
// 		if txn != nil {
// 			txn.NoticeError(nrpkgerrors.Wrap(err))
// 		}
// 		writeError(c, logger, errs.ValidationError(err))
// 		return
// 	}

// 	validationDuration := time.Since(validationStart)
// 	logger.Debug().Dur("validation_duration", validationDuration).Msg("validation successful")

// 	// Execute handler
// 	handlerStart := time.Now()
// 	result, err := handler(c, req)
// 	handlerDuration := time.Since(handlerStart)

// 	if err != nil {
// 		totalDuration := time.Since(start)
// 		logger.Error().
// 			Err(err).
// 			Dur("handler_duration", handlerDuration).
// 			Dur("total_duration", totalDuration).
// 			Msg("handler execution failed")

// 		if txn != nil {
// 			txn.NoticeError(nrpkgerrors.Wrap(err))
// 			txn.AddAttribute("handler.status", "error")
// 			txn.AddAttribute("handler.duration_ms", handlerDuration.Milliseconds())
// 			txn.AddAttribute("total.duration_ms", totalDuration.Milliseconds())
// 		}
// 		writeError(c, logger, err)
// 		return
// 	}

// 	totalDuration := time.Since(start)

// 	if txn != nil {
// 		txn.AddAttribute("handler.status", "success")
// 		txn.AddAttribute("handler.duration_ms", handlerDuration.Milliseconds())
// 		txn.AddAttribute("total.duration_ms", totalDuration.Milliseconds())
// 	}

// 	logger.Info().
// 		Dur("handler_duration", handlerDuration).
// 		Dur("validation_duration", validationDuration).
// 		Dur("total_duration", totalDuration).
// 		Msg("request completed successfully")

// 	c.JSON(status, result)
// }

// // Handle wraps a handler with validation, logging, metrics, tracing
// func Handle[Req Validatable, Res any](
// 	h Handler,
// 	handler HandlerFunc[Req, Res],
// 	status int,
// 	req Req,
// ) gin.HandlerFunc {
// 	return func(c *gin.Context) {
// 		handleRequest(c, req, func(c *gin.Context, req Req) (interface{}, error) {
// 			return handler(c, req)
// 		}, status)
// 	}
// }

// // HandleNoContent wraps a no-content handler
// func HandleNoContent[Req Validatable](
// 	h Handler,
// 	handler HandlerFuncNoContent[Req],
// 	status int,
// 	req Req,
// ) gin.HandlerFunc {
// 	return func(c *gin.Context) {
// 		handleRequest(c, req, func(c *gin.Context, req Req) (interface{}, error) {
// 			err := handler(c, req)
// 			return nil, err
// 		}, status)
// 	}
// }

// func handleQueryRequest[Req Validatable](
// 	c *gin.Context,
// 	req Req,
// 	handler func(c *gin.Context, req Req) (interface{}, error),
// 	status int,
// ) {
// 	start := time.Now()
// 	method := c.Request.Method
// 	path := c.FullPath()
// 	if path == "" {
// 		path = c.Request.URL.Path
// 	}

// 	txn := newrelic.FromContext(c.Request.Context())
// 	if txn != nil {
// 		txn.AddAttribute("handler.name", path)
// 	}

// 	logger := middleware.GetLogger(c).With().
// 		Str("method", method).
// 		Str("path", path).
// 		Logger()

// 	logger.Info().Msg("handling request")

// 	// === GIN QUERY BINDING ===
// 	bindStart := time.Now()

// 	if err := c.ShouldBindQuery(&req); err != nil && err != io.EOF {
// 		logger.Error().Err(err).Dur("bind_duration", time.Since(bindStart)).Msg("query binding failed")
// 		if txn != nil {
// 			txn.NoticeError(nrpkgerrors.Wrap(err))
// 		}
// 		writeError(c, logger, errs.ValidationError(err))
// 		return
// 	}

// 	// 2. Custom validation
// 	validationStart := time.Now()
// 	if err := req.Validate(); err != nil {
// 		logger.Error().Err(err).Dur("validation_duration", time.Since(validationStart)).Msg("custom validation failed")
// 		if txn != nil {
// 			txn.NoticeError(nrpkgerrors.Wrap(err))
// 		}
// 		writeError(c, logger, errs.ValidationError(err))
// 		return
// 	}

// 	validationDuration := time.Since(validationStart)
// 	logger.Debug().Dur("validation_duration", validationDuration).Msg("validation successful")

// 	// Execute handler
// 	handlerStart := time.Now()
// 	logger.Debug().Msg("ABOUT TO CALL QUERY HANDLER")

// result, err := handler(c, req)

// logger.Debug().
//     Interface("handler_result", result).
//     Err(err).
//     Msg("QUERY HANDLER RETURNED")
// 	handlerDuration := time.Since(handlerStart)

// 	if err != nil {
// 		totalDuration := time.Since(start)
// 		logger.Error().Err(err).Dur("handler_duration", handlerDuration).Dur("total_duration", totalDuration).Msg("handler execution failed")
// 		if txn != nil {
// 			txn.NoticeError(nrpkgerrors.Wrap(err))
// 			txn.AddAttribute("handler.status", "error")
// 			txn.AddAttribute("handler.duration_ms", handlerDuration.Milliseconds())
// 			txn.AddAttribute("total.duration_ms", totalDuration.Milliseconds())
// 		}
// 		writeError(c, logger, err)
// 		return
// 	}

// 	totalDuration := time.Since(start)

// 	if txn != nil {
// 		txn.AddAttribute("handler.status", "success")
// 		txn.AddAttribute("handler.duration_ms", handlerDuration.Milliseconds())
// 		txn.AddAttribute("total.duration_ms", totalDuration.Milliseconds())
// 	}

// 	logger.Info().Dur("handler_duration", handlerDuration).Dur("validation_duration", validationDuration).Dur("total_duration", totalDuration).Msg("request completed successfully")

// 	c.JSON(status, result)
// }

// // HandleQuery wraps a query-param handler with validation, logging, metrics, tracing
// func HandleQuery[Req Validatable, Res any](
// 	h Handler,
// 	handler HandlerFunc[Req, Res],
// 	status int,
// 	req Req,
// ) gin.HandlerFunc {
// 	return func(c *gin.Context) {
// 		handleQueryRequest(c, req, func(c *gin.Context, req Req) (interface{}, error) {
// 			return handler(c, req)
// 		}, status)
// 	}
// }