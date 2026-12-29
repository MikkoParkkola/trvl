package main

import (
	"fmt"
	"github.com/MikkoParkkola/trvl/mcp"
	"github.com/spf13/cobra"
)

func mcpCmd() *cobra.Command {
	var (
		httpMode              bool
		host                  string
		port                  int
		token                 string
		readToken             string
		writeToken            string
		oauthIntrospectionURL string
		oauthClientID         string
		oauthClientSecret     string
		oauthAudience         string
		oauthIssuer           string
		publicURL             string
	)

	cmd := &cobra.Command{
		Use: "mcp",
		// A client's configured line may carry extra words, and the server still
		// starts; a mistyped subcommand does not start one.
		Args: func(cmd *cobra.Command, args []string) error {
			for _, a := range args {
				if hint := didYouMean(cmd, a); hint != "" {
					return fmt.Errorf("unknown command %q for %q; %s", a, cmd.CommandPath(), hint)
				}
			}
			return nil
		},
		Short: "Start the MCP (Model Context Protocol) server",
		Long: `Start the trvl MCP server for AI agent integration.

By default, runs in stdio mode (JSON-RPC over stdin/stdout) for use with
Claude Code and other MCP-compatible clients.

Use --http to start an HTTP server instead. It listens on 127.0.0.1 by
default; pass --host explicitly for gateway or remote access. HTTP mode
requires explicit authentication: use --token, TRVL_MCP_TOKEN, scoped
read/write bearer tokens, or OAuth 2.1 access-token introspection. trvl acts as
the MCP resource server and expects the OAuth provider or gateway to handle
Authorization Code + PKCE.

For safety, HTTP mode without any token or OAuth introspection configured is
refused before binding a listener. See docs/REMOTE-MCP-OAUTH.md.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if httpMode {
				return mcp.RunHTTPWithOptions(mcp.HTTPServerOptions{
					Host:                  host,
					Port:                  port,
					Token:                 token,
					ReadToken:             readToken,
					WriteToken:            writeToken,
					OAuthIntrospectionURL: oauthIntrospectionURL,
					OAuthClientID:         oauthClientID,
					OAuthClientSecret:     oauthClientSecret,
					OAuthAudience:         oauthAudience,
					OAuthIssuer:           oauthIssuer,
					PublicURL:             publicURL,
				})
			}
			return mcp.Run()
		},
	}

	cmd.Flags().BoolVar(&httpMode, "http", false, "Run as HTTP server instead of stdio")
	cmd.Flags().StringVar(&host, "host", "127.0.0.1", "HTTP server host (only used with --http)")
	cmd.Flags().IntVar(&port, "port", 8080, "HTTP server port (only used with --http)")
	cmd.Flags().StringVar(&token, "token", "", "Bearer token for HTTP mode (default: TRVL_MCP_TOKEN)")
	cmd.Flags().StringVar(&readToken, "read-token", "", "Read-only bearer token for HTTP mode (default: TRVL_MCP_READ_TOKEN)")
	cmd.Flags().StringVar(&writeToken, "write-token", "", "Read/write bearer token for HTTP mode (default: TRVL_MCP_WRITE_TOKEN)")
	cmd.Flags().StringVar(&oauthIntrospectionURL, "oauth-introspection-url", "", "OAuth 2.1 token introspection URL for HTTP mode (default: TRVL_MCP_OAUTH_INTROSPECTION_URL)")
	cmd.Flags().StringVar(&oauthClientID, "oauth-client-id", "", "OAuth introspection client ID (default: TRVL_MCP_OAUTH_CLIENT_ID)")
	cmd.Flags().StringVar(&oauthClientSecret, "oauth-client-secret", "", "OAuth introspection client secret (default: TRVL_MCP_OAUTH_CLIENT_SECRET)")
	cmd.Flags().StringVar(&oauthAudience, "oauth-audience", "", "Required OAuth audience claim for HTTP mode (default: TRVL_MCP_OAUTH_AUDIENCE; derived from --public-url when unset)")
	cmd.Flags().StringVar(&oauthIssuer, "oauth-issuer", "", "OAuth authorization server issuer URL, required with --oauth-introspection-url (default: TRVL_MCP_OAUTH_ISSUER)")
	cmd.Flags().StringVar(&publicURL, "public-url", "", "Public URL clients use to reach this server, required with --oauth-introspection-url (default: TRVL_MCP_PUBLIC_URL)")

	cmd.AddCommand(mcpInstallCmd())

	return cmd
}
