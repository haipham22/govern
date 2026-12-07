package log

import (
	"os"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// New creates a new zap.SugaredLogger with the given options.
// If no options are provided, it uses sensible defaults:
// - Level: Info
// - Encoding: console (human-readable)
// - Output: stdout
func New(opts ...Option) *zap.SugaredLogger {
	cfg := &config{
		level:       zapcore.InfoLevel,
		encoding:    "console",
		timeFormat:  DefaultTimeFormat,
		timeKey:     "ts",
		levelKey:    "level",
		messageKey:  "msg",
		nameKey:     "logger",
		callerKey:   "caller",
		stacktrace:  "stacktrace",
		output:      zapcore.AddSync(os.Stdout),
		errorOutput: zapcore.AddSync(os.Stderr),
	}

	for _, opt := range opts {
		opt(cfg)
	}

	encoderConfig := zapcore.EncoderConfig{
		TimeKey:        cfg.timeKey,
		LevelKey:       cfg.levelKey,
		NameKey:        cfg.nameKey,
		CallerKey:      cfg.callerKey,
		FunctionKey:    zapcore.OmitKey,
		MessageKey:     cfg.messageKey,
		StacktraceKey:  cfg.stacktrace,
		LineEnding:     zapcore.DefaultLineEnding,
		EncodeLevel:    zapcore.CapitalLevelEncoder,
		EncodeTime:     zapcore.ISO8601TimeEncoder,
		EncodeDuration: zapcore.StringDurationEncoder,
		EncodeCaller:   zapcore.ShortCallerEncoder,
	}

	if cfg.encoding == "console" {
		encoderConfig.EncodeLevel = zapcore.CapitalColorLevelEncoder
	}
	encoderConfig.EncodeTime = zapcore.TimeEncoderOfLayout(cfg.timeFormat)

	encoder := zapcore.NewConsoleEncoder(encoderConfig)
	if cfg.encoding == "json" {
		encoder = zapcore.NewJSONEncoder(encoderConfig)
	}

	// Error-level entries also go to the dedicated error output when one is
	// explicitly supplied, so callers can split stderr from stdout.
	core := zapcore.NewCore(encoder, cfg.output, cfg.level)
	if cfg.explicitErrorOutput {
		core = zapcore.NewTee(core, zapcore.NewCore(encoder, cfg.errorOutput, zapcore.ErrorLevel))
	}

	logger := zap.New(core, zap.AddCaller(), zap.AddStacktrace(zapcore.ErrorLevel))
	return logger.Sugar()
}

// Default returns the default global logger.
func Default() *zap.SugaredLogger {
	return defaultLogger
}

// SetDefault sets the default global logger.
func SetDefault(logger *zap.SugaredLogger) {
	defaultLogger = logger
}

// Sync flushes any buffered log entries.
func Sync() error {
	return defaultLogger.Sync()
}
