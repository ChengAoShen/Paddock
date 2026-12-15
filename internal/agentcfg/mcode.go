package agentcfg

import "path/filepath"

var mcodeAgent = &Agent{
	ID: "mcode", Name: "MiniMax Code", Icon: "minimax", Bin: "mcode",
	Docs: "https://agent.minimax.io/docs/cli/", ACP: []string{"mcode", "acp"}, ACPBuiltin: true,
	Install: []Installer{
		{Via: "script", OS: unix, Cmd: "curl -fsSL https://filecdn.minimax.chat/public/install.sh | bash"},
		{Via: "script", OS: []string{"windows"}, Cmd: "irm https://filecdn.minimax.chat/public/install.ps1 | iex"},
		{Via: "npm", Cmd: "npm install -g @minimax-ai/code"},
	},
	Note: "wire with its own CLI: MCODE_PROVIDER_API_KEY=paddock mcode provider add --name paddock --base-url http://127.0.0.1:3535/v1 --api-format openai-responses --model MODEL --use",
	Files: func(e Env) Files {
		d := e.dirEnv("MINIMAX_DATA_DIR", ".minimax")
		return Files{Config: filepath.Join(d, "config.yaml"), Skills: filepath.Join(d, "skills")}
	},
}
