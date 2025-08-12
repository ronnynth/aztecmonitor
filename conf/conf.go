package conf

type Aztec struct {
	HostIP      string `yaml:"host_ip" json:"host_ip"`
	HostName    string `yaml:"host_name" json:"host_name"`
	RPCPort     int    `yaml:"rpc_port" json:"rpc_port"`
	TCPPort     int    `yaml:"tcp_port" json:"tcp_port"`
	Address     string `yaml:"address" json:"address"`
	L1ChainRPC  string `yaml:"l1_chain_rpc" json:"l1_chain_rpc"`
	CheckSecond int    `yaml:"check_second" json:"check_second"`
}

type ServerConfig struct {
	HTTPPort  int `yaml:"http_port" json:"http_port"`
	PprofPort int `yaml:"pprof_port" json:"pprof_port"`
}

type NodeConfig struct {
	Server *ServerConfig `yaml:"server" json:"server"`
	Aztec  []*Aztec      `yaml:"aztec" json:"aztec"`
}
