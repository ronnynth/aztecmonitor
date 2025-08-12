package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	_ "net/http/pprof"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "aztecmonitor/base"
	"aztecmonitor/conf"
	"aztecmonitor/sched"

	"github.com/golang/glog"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"gopkg.in/yaml.v2"
)

var (
	confPath string
	ac       = conf.NodeConfig{}
)

func init() {
	// Initialize command line flags
	flag.StringVar(&confPath, "conf", "./config.yaml", "config file path")
	flag.Parse()
}

func loadConf(path string) error {
	yamlFile, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read config file %s: %w", path, err)
	}

	if err := yaml.Unmarshal(yamlFile, &ac); err != nil {
		return fmt.Errorf("failed to parse config file %s: %w", path, err)
	}

	// Validate configuration
	if err := validateConfig(&ac); err != nil {
		return fmt.Errorf("invalid config: %w", err)
	}

	return nil
}

func validateConfig(config *conf.NodeConfig) error {
	if len(config.Aztec) == 0 {
		return fmt.Errorf("no monitoring targets configured")
	}

	// Set default server configuration if not provided
	if config.Server == nil {
		config.Server = &conf.ServerConfig{
			HTTPPort:  3008,
			PprofPort: 6068,
		}
	} else {
		if config.Server.HTTPPort == 0 {
			config.Server.HTTPPort = 3008
		}
		if config.Server.PprofPort == 0 {
			config.Server.PprofPort = 6068
		}
	}

	// Validate Aztec configurations
	for i, aztec := range config.Aztec {
		if aztec.HostName == "" {
			return fmt.Errorf("aztec[%d]: host_name is required", i)
		}
		if aztec.HostIP == "" {
			return fmt.Errorf("aztec[%d]: host_ip is required", i)
		}
		if aztec.RPCPort == 0 {
			return fmt.Errorf("aztec[%d]: rpc_port is required", i)
		}
		if aztec.TCPPort == 0 {
			return fmt.Errorf("aztec[%d]: tcp_port is required", i)
		}
		if aztec.L1ChainRPC == "" {
			return fmt.Errorf("aztec[%d]: l1_chain_rpc is required", i)
		}
		if aztec.Address == "" {
			return fmt.Errorf("aztec[%d]: address is required", i)
		}
	}

	return nil
}

func setupHTTPServer(port int) *http.Server {
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.Handler())
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})

	return &http.Server{
		Addr:         fmt.Sprintf(":%d", port),
		Handler:      mux,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  30 * time.Second,
	}
}

func startPprofServer(port int) {
	pprofServer := &http.Server{
		Addr:         fmt.Sprintf("localhost:%d", port),
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 5 * time.Second,
		IdleTimeout:  15 * time.Second,
	}

	go func() {
		if err := pprofServer.ListenAndServe(); err != http.ErrServerClosed {
			glog.Errorf("pprof server error: %v", err)
		}
	}()
}

func gracefulShutdown(ctx context.Context, cancel context.CancelFunc, controller *sched.Controller, server *http.Server) {
	// Wait for interrupt signals
	term := make(chan os.Signal, 1)
	signal.Notify(term, os.Interrupt, syscall.SIGTERM, syscall.SIGQUIT)

	sig := <-term
	glog.Infof("Received signal %v, starting graceful shutdown...", sig)

	// Create shutdown timeout context
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer shutdownCancel()

	// Stop controller
	glog.Info("Stopping controller...")
	controller.Stop()

	// Cancel application context
	cancel()

	// Shutdown HTTP server
	glog.Info("Shutting down HTTP server...")
	if err := server.Shutdown(shutdownCtx); err != nil {
		glog.Errorf("Error during server shutdown: %v", err)
	} else {
		glog.Info("HTTP server shutdown completed")
	}
}

func main() {
	defer glog.Flush()

	// Load configuration
	if err := loadConf(confPath); err != nil {
		glog.Fatalf("Failed to load config: %v", err)
	}

	glog.Infof("Loaded config from %s", confPath)
	glog.Infof("Monitoring %d Aztec nodes", len(ac.Aztec))

	// Create application context
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Create controller
	controller := sched.NewController(ctx, &ac)

	// Setup HTTP server
	server := setupHTTPServer(ac.Server.HTTPPort)

	// Start pprof server
	startPprofServer(ac.Server.PprofPort)

	// Start graceful shutdown handler
	go gracefulShutdown(ctx, cancel, controller, server)

	// Start controller
	glog.Info("Starting blockchain monitor...")
	controller.Start()

	// Start HTTP server
	glog.Infof("HTTP server listening on %s", server.Addr)
	if err := server.ListenAndServe(); err != http.ErrServerClosed {
		glog.Errorf("HTTP server error: %v", err)
	}

	glog.Info("Application shutdown completed")
}
