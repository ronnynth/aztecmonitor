package aztec

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"time"

	"aztecmonitor/base"
	"aztecmonitor/conf"

	"github.com/golang/glog"
)

// JSON-RPC request structure
type jsonRPCRequest struct {
	JSONRPC string      `json:"jsonrpc"`
	Method  string      `json:"method"`
	Params  interface{} `json:"params"`
	ID      int         `json:"id"`
}

// JSON-RPC response structure
type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int             `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *jsonRPCError   `json:"error,omitempty"`
}

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Structures for API responses
type L2Tips struct {
	Latest struct {
		Number int    `json:"number"`
		Hash   string `json:"hash"`
	} `json:"latest"`
	Proven struct {
		Number int    `json:"number"`
		Hash   string `json:"hash"`
	} `json:"proven"`
	Finalized struct {
		Number int    `json:"number"`
		Hash   string `json:"hash"`
	} `json:"finalized"`
}

type NodeInfo struct {
	NodeVersion string `json:"nodeVersion"`
	L1ChainID   int    `json:"l1ChainId"`
}

type AztecCheckerImpl struct {
	*conf.Aztec
	base.BaseChecker

	ctx        context.Context
	httpClient *http.Client

	// Cache for node info
	nodeVersion string
	l1ChainID   string

	// URLs
	rpcURL string
}

func NewAztecCheckerImpl(ctx context.Context, conf *conf.Aztec) base.CheckerTrait {
	checker := &AztecCheckerImpl{
		Aztec: conf,
		BaseChecker: base.BaseChecker{
			ChainName:    "aztec",
			HostName:     conf.HostName,
			ChainId:      "", // Will be populated from node info
			NodeVersion:  "", // Will be populated from node info
			ProtocolName: "aztec",
		},
		ctx: ctx,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
			Transport: &http.Transport{
				DialContext: (&net.Dialer{
					Timeout:   10 * time.Second,
					KeepAlive: 30 * time.Second,
				}).DialContext,
				MaxIdleConns:        100,
				MaxIdleConnsPerHost: 10,
				IdleConnTimeout:     90 * time.Second,
			},
		},
		rpcURL: fmt.Sprintf("http://%s:%d", conf.HostIP, conf.RPCPort),
	}

	// Set default check interval
	if checker.CheckSecond == 0 {
		checker.CheckSecond = 30
	}

	// Get initial node info
	checker.updateNodeInfo()

	return checker
}

// makeJSONRPCCall makes a JSON-RPC call to the Aztec node
func (chain *AztecCheckerImpl) makeJSONRPCCall(method string, params interface{}) (json.RawMessage, error) {
	request := jsonRPCRequest{
		JSONRPC: "2.0",
		Method:  method,
		Params:  params,
		ID:      1,
	}

	requestBody, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(chain.ctx, "POST", chain.rpcURL, bytes.NewReader(requestBody))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := chain.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to make request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	var response jsonRPCResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("failed to unmarshal response: %w", err)
	}

	if response.Error != nil {
		return nil, fmt.Errorf("RPC error: %d - %s", response.Error.Code, response.Error.Message)
	}

	return response.Result, nil
}

// updateNodeInfo fetches and caches node information
func (chain *AztecCheckerImpl) updateNodeInfo() {
	result, err := chain.makeJSONRPCCall("node_getNodeInfo", []interface{}{})
	if err != nil {
		glog.Errorf("[updateNodeInfo] Failed to get node info: %v", err)
		return
	}

	var nodeInfo NodeInfo
	if err := json.Unmarshal(result, &nodeInfo); err != nil {
		glog.Errorf("[updateNodeInfo] Failed to unmarshal node info: %v", err)
		return
	}

	chain.nodeVersion = nodeInfo.NodeVersion
	chain.l1ChainID = fmt.Sprintf("%d", nodeInfo.L1ChainID)
	chain.BaseChecker.NodeVersion = nodeInfo.NodeVersion
	chain.BaseChecker.ChainId = chain.l1ChainID

	glog.V(5).Infof("[updateNodeInfo] Node %s version: %s, L1 Chain ID: %s",
		chain.Aztec.HostName, chain.nodeVersion, chain.l1ChainID)
}

// checkNodeStatus checks if the node is ready
func (chain *AztecCheckerImpl) checkNodeStatus() {
	result, err := chain.makeJSONRPCCall("node_isReady", []interface{}{})
	if err != nil {
		glog.Errorf("[checkNodeStatus] Failed to check node status: %v", err)
		chain.updateMetrics(0, chain.Aztec.HostIP, chain.nodeVersion, chain.l1ChainID, chain.Aztec.Address)
		return
	}

	var isReady bool
	if err := json.Unmarshal(result, &isReady); err != nil {
		glog.Errorf("[checkNodeStatus] Failed to unmarshal node status: %v", err)
		chain.updateMetrics(0, chain.Aztec.HostIP, chain.nodeVersion, chain.l1ChainID, chain.Aztec.Address)
		return
	}

	status := float64(0)
	if isReady {
		status = 1
	}

	chain.updateMetrics(status, chain.Aztec.HostIP, chain.nodeVersion, chain.l1ChainID, chain.Aztec.Address)
	glog.V(5).Infof("[checkNodeStatus] Node %s ready status: %v", chain.Aztec.HostName, isReady)
}

// checkL2Tips checks the latest, proven, and finalized block numbers
func (chain *AztecCheckerImpl) checkL2Tips() {
	result, err := chain.makeJSONRPCCall("node_getL2Tips", []interface{}{})
	if err != nil {
		glog.Errorf("[checkL2Tips] Failed to get L2 tips: %v", err)
		return
	}

	var tips L2Tips
	if err := json.Unmarshal(result, &tips); err != nil {
		glog.Errorf("[checkL2Tips] Failed to unmarshal L2 tips: %v", err)
		return
	}

	labels := []string{chain.Aztec.HostName, chain.Aztec.HostIP, chain.nodeVersion, chain.l1ChainID, chain.Aztec.Address}

	base.AztecLatestNumber.WithLabelValues(labels...).Set(float64(tips.Latest.Number))
	base.AztecProvenNumber.WithLabelValues(labels...).Set(float64(tips.Proven.Number))
	base.AztecFinalizedStatus.WithLabelValues(labels...).Set(float64(tips.Finalized.Number))

	glog.V(5).Infof("[checkL2Tips] Node %s - Latest: %d, Proven: %d, Finalized: %d",
		chain.Aztec.HostName, tips.Latest.Number, tips.Proven.Number, tips.Finalized.Number)
}

// checkL1Balance checks the L1 balance of the configured address
func (chain *AztecCheckerImpl) checkL1Balance() {
	if chain.Aztec.Address == "" || chain.Aztec.L1ChainRPC == "" {
		glog.V(5).Infof("[checkL1Balance] Skipping L1 balance check - address or L1 RPC not configured")
		return
	}

	request := jsonRPCRequest{
		JSONRPC: "2.0",
		Method:  "eth_getBalance",
		Params:  []interface{}{chain.Aztec.Address, "latest"},
		ID:      1,
	}

	requestBody, err := json.Marshal(request)
	if err != nil {
		glog.Errorf("[checkL1Balance] Failed to marshal request: %v", err)
		return
	}

	req, err := http.NewRequestWithContext(chain.ctx, "POST", chain.Aztec.L1ChainRPC, bytes.NewReader(requestBody))
	if err != nil {
		glog.Errorf("[checkL1Balance] Failed to create request: %v", err)
		return
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := chain.httpClient.Do(req)
	if err != nil {
		glog.Errorf("[checkL1Balance] Failed to make request: %v", err)
		return
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		glog.Errorf("[checkL1Balance] Failed to read response: %v", err)
		return
	}

	var response jsonRPCResponse
	if err := json.Unmarshal(body, &response); err != nil {
		glog.Errorf("[checkL1Balance] Failed to unmarshal response: %v", err)
		return
	}

	if response.Error != nil {
		glog.Errorf("[checkL1Balance] RPC error: %d - %s", response.Error.Code, response.Error.Message)
		return
	}

	var balanceHex string
	if err := json.Unmarshal(response.Result, &balanceHex); err != nil {
		glog.Errorf("[checkL1Balance] Failed to unmarshal balance: %v", err)
		return
	}

	// Convert hex to big.Int
	balance := new(big.Int)
	if _, ok := balance.SetString(balanceHex[2:], 16); !ok {
		glog.Errorf("[checkL1Balance] Failed to parse balance hex: %s", balanceHex)
		return
	}

	// Convert to ETH (divide by 10^18)
	ethBalance := new(big.Float).SetInt(balance)
	divisor := new(big.Float).SetFloat64(1e18)
	ethBalance.Quo(ethBalance, divisor)

	balanceFloat, _ := ethBalance.Float64()

	labels := []string{chain.Aztec.HostName, chain.Aztec.HostIP, chain.nodeVersion, chain.l1ChainID, chain.Aztec.Address}
	base.AddressL1Balance.WithLabelValues(labels...).Set(balanceFloat)

	glog.V(5).Infof("[checkL1Balance] Address %s L1 balance: %f ETH", chain.Aztec.Address, balanceFloat)
}

// checkP2PStatus checks if the P2P TCP port is accessible
func (chain *AztecCheckerImpl) checkP2PStatus() {
	address := fmt.Sprintf("%s:%d", chain.Aztec.HostIP, chain.Aztec.TCPPort)

	conn, err := net.DialTimeout("tcp", address, 5*time.Second)
	status := float64(0)
	if err == nil {
		status = 1
		conn.Close()
	}

	labels := []string{chain.Aztec.HostName, chain.Aztec.HostIP, chain.nodeVersion, chain.l1ChainID, chain.Aztec.Address}
	base.AztecP2PStatus.WithLabelValues(labels...).Set(status)

	glog.V(5).Infof("[checkP2PStatus] Node %s P2P port %d status: %v",
		chain.Aztec.HostName, chain.Aztec.TCPPort, status == 1)
}

// updateMetrics updates the node status metric
func (chain *AztecCheckerImpl) updateMetrics(status float64, hostIP, nodeVersion, l1ChainID, address string) {
	labels := []string{chain.Aztec.HostName, hostIP, nodeVersion, l1ChainID, address}
	base.AztecNodeStatus.WithLabelValues(labels...).Set(status)
}

func (chain *AztecCheckerImpl) RunCheck() {
	chain.updateNodeInfo()
	chain.checkNodeStatus()
	chain.checkL2Tips()
	chain.checkL1Balance()
	chain.checkP2PStatus()
}

// subscribe is the main monitoring loop
func (chain *AztecCheckerImpl) subscribe() {
	ticker := base.CheckSecondToTicker(chain.CheckSecond, 30)
	defer ticker.Stop()
	
	chain.RunCheck()

	for {
		if !base.WaitForContextOrTicker(chain.ctx, ticker) {
			glog.V(5).Info("[subscribe] Received stop signal, exited")
			return
		}

		// Check all metrics
		chain.RunCheck()
	}
}

// Interface implementation methods
func (chain *AztecCheckerImpl) GetHostName() string {
	return chain.Aztec.HostName
}

func (chain *AztecCheckerImpl) GetChainId() string {
	return chain.BaseChecker.ChainId
}

func (chain *AztecCheckerImpl) GetNodeVersion() string {
	return chain.BaseChecker.NodeVersion
}

func (chain *AztecCheckerImpl) GetChainName() string {
	return chain.BaseChecker.ChainName
}

func (chain *AztecCheckerImpl) GetProtocolName() string {
	return chain.BaseChecker.ProtocolName
}

func (chain *AztecCheckerImpl) Start() {
	glog.Infof("[Aztec] Starting checker for %s (%s:%d)", chain.Aztec.HostName, chain.Aztec.HostIP, chain.Aztec.RPCPort)
	chain.subscribe()
}
