package cli

import (
	"time"

	"github.com/spf13/cobra"
)

// GlobalFlags are the flags shared by every subcommand.
type GlobalFlags struct {
	Timeout      time.Duration
	Format       string
	UserAgent    string
	CookieFile   string
	CookieHeader string
}

var globals GlobalFlags

// NewRoot builds the top-level cobra command with all subcommands registered.
func NewRoot(version string) *cobra.Command {
	cmd := &cobra.Command{
		Use:           "cnki",
		Short:         "CNKI (知网) 参考文献检索与引用导出 CLI",
		Long:          "cnki 通过 HTTP 访问中国知网 kns8s 接口，用于查找参考文献，支持关键词检索、论文详情抽取、参考文献列表与 GB/T 7714 风格引用导出。",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	pf := cmd.PersistentFlags()
	pf.DurationVar(&globals.Timeout, "timeout", 90*time.Second, "单次命令整体超时")
	pf.StringVar(&globals.Format, "format", "json", "输出格式：json|table|citation|markdown")
	pf.StringVar(&globals.UserAgent, "user-agent", "", "HTTP User-Agent（默认模拟 Chrome）")
	pf.StringVar(&globals.CookieFile, "cookie-file", "", "浏览器导出的 CNKI cookie 文件（JSON 或 Netscape cookies.txt；也可用 CNKI_COOKIE_FILE）")
	pf.StringVar(&globals.CookieHeader, "cookie", "", "原始 Cookie 请求头，例如 'name=value; name2=value2'（也可用 CNKI_COOKIE）")

	cmd.AddCommand(
		newSearchCmd(),
		newDetailCmd(),
		newRefsCmd(),
	)
	return cmd
}
