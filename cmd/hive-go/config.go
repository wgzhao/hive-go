package main

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/wgzhao/hive-go"
	"github.com/wgzhao/hive-go/cmd/hive-go/internal/hiveconf"
	"golang.org/x/term"
)

type resolvedOptions struct {
	cfg hive.Config

	execute     []string
	file        string
	initFiles   []string
	noHiveRC    bool
	hiveConfDir string
	beeline     *hiveconf.BeelineConfig

	format          string
	delimiterForDSV string
	outputFile      string
	nullString      string
	noHeader        bool
	noHeaderForced  bool
	showTablePrefix bool
	verbose         bool
	timing          bool
	silent          bool
	showLogs        bool
	showProgress    bool
	force           bool
	delimiter       string
	stream          bool
	maxColumnWidth  int
	maxWidth        int
	autoWidth       bool
	binaryFormat    string

	historyFile string
	noHistory   bool
	highlight   bool

	vars *variables
}

type urlOptions struct {
	host      string
	port      int
	hosts     []string
	database  string
	username  string
	password  string
	proxyUser string
	auth      string
	transport string
	httpPath  string
	ssl       *bool
	saslQop   string
	hiveconf  []string
	hivevar   []string
}

func resolveOptions(o *cliOptions) (*resolvedOptions, error) {
	if o.passwordFile != "" {
		if o.password != "" {
			return nil, fmt.Errorf("--password and --password-file are mutually exclusive")
		}
		data, err := os.ReadFile(o.passwordFile)
		if err != nil {
			return nil, fmt.Errorf("read password file: %w", err)
		}
		o.password = strings.TrimRight(string(data), "\r\n")
		if o.password == "" {
			return nil, fmt.Errorf("password file %s is empty", o.passwordFile)
		}
		if info, err := os.Stat(o.passwordFile); err == nil && info.Mode().Perm()&0o077 != 0 {
			fmt.Fprintf(os.Stderr, "Warning: password file %s is accessible by other users (mode %04o)\n",
				o.passwordFile, info.Mode().Perm())
		}
	}

	for _, initPath := range o.initFiles {
		if initPath == "-" {
			return nil, fmt.Errorf("--init-file cannot read from stdin; pass a file path")
		}
	}

	delimiter := o.delimiter
	if delimiter == "" {
		delimiter = ";"
	}
	if err := validateDelimiter(delimiter); err != nil {
		return nil, err
	}
	if o.maxColumnWidth < 0 {
		return nil, fmt.Errorf("--max-column-width must be zero or positive")
	}

	maxWidth, autoWidth, err := parseMaxWidth(o.maxWidth)
	if err != nil {
		return nil, fmt.Errorf("--max-width: %w", err)
	}

	rawDSVDelimiter := o.delimiterForDSV
	if !o.delimiterForDSVSet {
		if v := os.Getenv("HIVE_DELIMITER_FOR_DSV"); v != "" {
			rawDSVDelimiter = v
		}
	}
	dsvDelimiter, err := parseDSVDelimiter(rawDSVDelimiter)
	if err != nil {
		return nil, fmt.Errorf("--delimiter-for-dsv: %w", err)
	}

	format := o.format
	if !o.formatSet {
		if v := os.Getenv("HIVE_OUTPUT_FORMAT"); v != "" {
			format = v
		}
	}
	format = normalizeOutputFormat(format)
	if format == "" {
		format = "table"
	}

	binaryFormat := strings.ToLower(strings.TrimSpace(o.binaryFormat))
	if binaryFormat == "" {
		binaryFormat = "base64"
	}
	switch binaryFormat {
	case "text", "base64", "hex":
	default:
		return nil, fmt.Errorf("unsupported binary format %q (use text, base64 or hex)", o.binaryFormat)
	}

	nullString := o.nullString
	if o.nullEmpty {
		if o.nullStringSeen {
			return nil, fmt.Errorf("--null-string and --null-empty are mutually exclusive")
		}
		nullString = ""
	}

	highlight, err := resolveHighlight(o.color)
	if err != nil {
		return nil, err
	}

	showLogs := false
	if v := os.Getenv("HIVE_SHOW_LOGS"); v != "" {
		b, err := parseBoolSetting(v)
		if err != nil {
			return nil, fmt.Errorf("HIVE_SHOW_LOGS: %w", err)
		}
		showLogs = b
	}
	if o.showLogsSet {
		showLogs = o.showLogs
	}
	if o.silent {
		showLogs = false
	}

	progressMode := o.progress
	if progressMode == "" {
		progressMode = os.Getenv("HIVE_PROGRESS")
	}
	showProgress, err := resolveProgress(progressMode, o.silent)
	if err != nil {
		return nil, err
	}

	res := &resolvedOptions{
		execute:         o.execute,
		file:            o.file,
		initFiles:       o.initFiles,
		noHiveRC:        o.noHiveRC,
		format:          format,
		delimiterForDSV: dsvDelimiter,
		outputFile:      o.outputFile,
		nullString:      nullString,
		noHeader:        o.noHeader,
		noHeaderForced:  o.noHeader,
		showTablePrefix: o.showTablePrefix,
		verbose:         o.verbose,
		timing:          o.timing,
		silent:          o.silent,
		showLogs:        showLogs,
		showProgress:    showProgress,
		force:           o.force,
		delimiter:       delimiter,
		stream:          o.stream,
		maxColumnWidth:  o.maxColumnWidth,
		maxWidth:        maxWidth,
		autoWidth:       autoWidth,
		binaryFormat:    binaryFormat,
		noHistory:       o.noHistory,
		historyFile:     o.historyFile,
		highlight:       highlight,
		vars:            newVariables(),
	}
	if !isValidOutputFormat(res.format) {
		return nil, fmt.Errorf("unsupported output format %q (use table, vertical, markdown, csv, tsv, dsv, json or jsonl)", format)
	}

	cfg := hive.Config{
		Host:           "localhost",
		Auth:           hive.AuthNone,
		Transport:      hive.TransportBinary,
		FetchSize:      1000,
		ConnectTimeout: o.connectTimeout,
		SocketTimeout:  o.socketTimeout,
		QueryTimeout:   o.queryTimeout,
		Protocol:       "auto",
	}

	// hive-site.xml
	site := map[string]string{}
	if dir := hiveconf.DefaultDir(); dir != "" {
		res.hiveConfDir = dir
		loaded, err := hiveconf.Load(dir)
		if err != nil {
			return nil, err
		}
		site = loaded
	}
	res.vars.seedHiveConf(site)

	var siteBinaryPort, siteHTTPPort int
	var siteSaslQop string
	if v := strings.TrimSpace(site["hive.server2.thrift.bind.host"]); isUsableBindHost(v) {
		cfg.Host = v
	}
	if v := site["hive.server2.transport.mode"]; v != "" {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "binary", "all":
			cfg.Transport = hive.TransportBinary
		case "http":
			cfg.Transport = hive.TransportHTTP
		}
	}
	if v := site["hive.server2.use.SSL"]; v != "" {
		b, err := parseBoolSetting(v)
		if err != nil {
			return nil, fmt.Errorf("hive.server2.use.SSL: %w", err)
		}
		cfg.SSL = b
	}
	if v := site["hive.server2.thrift.http.path"]; v != "" {
		cfg.HTTPPath = v
	}
	if v := site["hive.server2.thrift.port"]; v != "" {
		port, err := strconv.Atoi(v)
		if err != nil {
			return nil, fmt.Errorf("invalid hive.server2.thrift.port %q: %w", v, err)
		}
		siteBinaryPort = port
	}
	if v := site["hive.server2.thrift.http.port"]; v != "" {
		port, err := strconv.Atoi(v)
		if err != nil {
			return nil, fmt.Errorf("invalid hive.server2.thrift.http.port %q: %w", v, err)
		}
		siteHTTPPort = port
	}
	if v := site["hive.server2.authentication"]; v != "" {
		auth, err := normalizeAuth(v)
		if err != nil {
			return nil, fmt.Errorf("hive.server2.authentication: %w", err)
		}
		cfg.Auth = auth
	}
	if v := strings.TrimSpace(site["hive.server2.thrift.sasl.qop"]); v != "" {
		siteSaslQop = v
	}

	sessionConf := map[string]string{}

	// Optional beeline-site.xml / beeline-hs2-connection.xml defaults and aliases.
	beelineCfg, err := hiveconf.LoadBeeline(res.hiveConfDir)
	if err != nil {
		return nil, err
	}
	res.beeline = beelineCfg

	if beelineCfg != nil {
		if beelineCfg.DefaultURL != "" {
			if err := applyURLString(beelineCfg.DefaultURL, &cfg, res.vars, sessionConf, &siteSaslQop, false); err != nil {
				return nil, fmt.Errorf("beeline-site.xml default URL: %w", err)
			}
		}
		if err := applyBeelineConnectionProps(beelineCfg.Properties, &cfg, res.vars, sessionConf, &siteSaslQop); err != nil {
			return nil, fmt.Errorf("beeline-hs2-connection.xml: %w", err)
		}
	}

	// Environment. URL-level values are applied after these.
	if v := os.Getenv("HIVE_HOST"); v != "" {
		cfg.Host = v
		cfg.Hosts = nil
	}
	if v := os.Getenv("HIVE_PORT"); v != "" {
		port, err := strconv.Atoi(v)
		if err != nil {
			return nil, fmt.Errorf("invalid HIVE_PORT %q: %w", v, err)
		}
		cfg.Port = port
	}
	if v := os.Getenv("HIVE_DATABASE"); v != "" {
		cfg.Database = v
	}
	if v := os.Getenv("HIVE_USER"); v != "" {
		cfg.Username = v
	}
	if v := os.Getenv("HIVE_PASSWORD"); v != "" {
		cfg.Password = v
	}
	if v := os.Getenv("HIVE_PROXY_USER"); v != "" {
		cfg.ProxyUser = v
	}
	if v := os.Getenv("HIVE_AUTH"); v != "" {
		auth, err := normalizeAuth(v)
		if err != nil {
			return nil, fmt.Errorf("HIVE_AUTH: %w", err)
		}
		cfg.Auth = auth
	}
	if v := os.Getenv("HIVE_TRANSPORT"); v != "" {
		mode, err := normalizeTransport(v)
		if err != nil {
			return nil, fmt.Errorf("HIVE_TRANSPORT: %w", err)
		}
		cfg.Transport = mode
	}
	if v := os.Getenv("HIVE_HTTP_PATH"); v != "" {
		cfg.HTTPPath = v
	}
	envSSLSet := false
	if v := os.Getenv("HIVE_SSL"); v != "" {
		b, err := parseBoolSetting(v)
		if err != nil {
			return nil, fmt.Errorf("HIVE_SSL: %w", err)
		}
		cfg.SSL = b
		envSSLSet = true
	}
	if v := os.Getenv("HIVE_SSL_CA"); v != "" {
		cfg.SSLCAFile = v
		if !envSSLSet {
			cfg.SSL = true
		}
	}
	if v := os.Getenv("HIVE_SSL_INSECURE"); v != "" {
		b, err := parseBoolSetting(v)
		if err != nil {
			return nil, fmt.Errorf("HIVE_SSL_INSECURE: %w", err)
		}
		cfg.SSLInsecure = b
		if b && !envSSLSet {
			cfg.SSL = true
		}
	}
	if v := os.Getenv("HIVE_PROTOCOL"); v != "" {
		cfg.Protocol = v
	}
	if v := os.Getenv("HIVE_FETCH_SIZE"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return nil, fmt.Errorf("invalid HIVE_FETCH_SIZE %q: %w", v, err)
		}
		cfg.FetchSize = n
	}

	// Saved connection alias (--connection / HIVE_CONNECTION) or URL.
	connAlias := o.connection
	if connAlias == "" && o.url == "" {
		connAlias = os.Getenv("HIVE_CONNECTION")
	}
	if connAlias != "" && o.url != "" {
		return nil, fmt.Errorf("--url and --connection are mutually exclusive")
	}

	rawURL := o.url
	if connAlias != "" {
		aliasURL, ok := res.beeline.LookupAlias(connAlias)
		if !ok {
			if names := res.beeline.AliasNames(); len(names) > 0 {
				return nil, fmt.Errorf("unknown connection alias %q (available: %s)", connAlias, strings.Join(names, ", "))
			}
			return nil, fmt.Errorf("unknown connection alias %q (no aliases defined in beeline-site.xml or beeline-hs2-connection.xml)", connAlias)
		}
		rawURL = aliasURL
	}
	if rawURL == "" {
		rawURL = os.Getenv("HIVE_SERVER2_URL")
	}
	if rawURL == "" {
		rawURL = os.Getenv("HIVE_URL")
	}
	urlSaslQop := ""
	if rawURL != "" {
		if err := applyURLString(rawURL, &cfg, res.vars, sessionConf, &urlSaslQop, true); err != nil {
			return nil, err
		}
	}

	// CLI flags have the highest precedence.
	if o.host != "" {
		cfg.Host = o.host
		cfg.Hosts = nil
	}
	if o.port != 0 {
		cfg.Port = o.port
	}
	if o.database != "" {
		cfg.Database = o.database
	}
	if o.username != "" {
		cfg.Username = o.username
	}
	if o.password != "" {
		cfg.Password = o.password
	}
	if o.proxyUser != "" {
		cfg.ProxyUser = o.proxyUser
	}
	if o.auth != "" {
		auth, err := normalizeAuth(o.auth)
		if err != nil {
			return nil, err
		}
		cfg.Auth = auth
	}
	if o.transport != "" {
		mode, err := normalizeTransport(o.transport)
		if err != nil {
			return nil, err
		}
		cfg.Transport = mode
	}
	if o.httpPath != "" {
		cfg.HTTPPath = o.httpPath
	}
	if o.sslSet {
		cfg.SSL = o.ssl
	}
	if o.sslCAFile != "" {
		cfg.SSLCAFile = o.sslCAFile
		if !o.sslSet {
			cfg.SSL = true
		}
	}
	if o.sslInsecure {
		cfg.SSLInsecure = true
		if !o.sslSet {
			cfg.SSL = true
		}
	}
	if !cfg.SSL {
		// Explicit --ssl=false or ;ssl=false disables TLS even if lower-precedence
		// SSL CA/insecure env vars were set; clear them so hive.Config.normalize
		// does not re-enable SSL.
		cfg.SSLCAFile = ""
		cfg.SSLInsecure = false
	}
	if cfg.Port == 0 {
		if cfg.Transport == hive.TransportHTTP && siteHTTPPort != 0 {
			cfg.Port = siteHTTPPort
		} else if cfg.Transport == hive.TransportBinary && siteBinaryPort != 0 {
			cfg.Port = siteBinaryPort
		}
	}
	if o.protocol != "" {
		cfg.Protocol = o.protocol
	}
	if o.fetchSize > 0 {
		cfg.FetchSize = o.fetchSize
	}
	if err := res.vars.add(o.hiveconf, res.vars.hiveconf); err != nil {
		return nil, fmt.Errorf("--hiveconf: %w", err)
	}
	if err := res.vars.add(o.hiveconf, sessionConf); err != nil {
		return nil, fmt.Errorf("--hiveconf: %w", err)
	}
	if err := res.vars.add(o.hivevar, res.vars.hivevar); err != nil {
		return nil, fmt.Errorf("--hivevar: %w", err)
	}
	if cfg.ProxyUser != "" {
		res.vars.hiveconf["hive.server2.proxy.user"] = cfg.ProxyUser
	}
	if len(sessionConf) > 0 {
		cfg.SessionConfig = sessionConf
	}

	// Honor hive.cli.print.header from hive-site.xml / URL / --hiveconf unless
	// --no-header was explicitly passed on the command line.
	if !o.noHeader {
		if v, ok := lookupCaseInsensitive(res.vars.hiveconf, "hive.cli.print.header"); ok {
			if b, err := parseBoolSetting(v); err == nil {
				res.noHeader = !b
			}
		}
	}

	// Fail fast if SASL QOP requires auth-int or auth-conf (not supported in
	// SASL PLAIN binary mode). An explicit URL ;saslQop= overrides site defaults.
	if urlSaslQop != "" {
		if err := validateSaslQop(urlSaslQop); err != nil {
			return nil, fmt.Errorf("URL saslQop: %w", err)
		}
	} else if siteSaslQop != "" && cfg.Transport == hive.TransportBinary && cfg.Auth != hive.AuthNosASL {
		if err := validateSaslQop(siteSaslQop); err != nil {
			return nil, fmt.Errorf("hive.server2.thrift.sasl.qop: %w", err)
		}
	}
	if o.verbose {
		cfg.Logf = func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, format+"\n", args...)
		}
	}

	if cfg.Auth == hive.AuthLDAP && cfg.Password == "" {
		if !isTerminal(os.Stdin) {
			return nil, fmt.Errorf("LDAP authentication requires a password (use --password or HIVE_PASSWORD)")
		}
		password, err := promptPassword()
		if err != nil {
			return nil, err
		}
		cfg.Password = password
	}

	res.cfg = cfg
	res.historyFile = resolveHistoryFile(res.historyFile, res.noHistory)
	return res, nil
}

func normalizeAuth(s string) (hive.AuthMode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "none", "anonymous":
		return hive.AuthNone, nil
	case "nosasl", "no_sasl", "no-sasl":
		return hive.AuthNosASL, nil
	case "ldap":
		return hive.AuthLDAP, nil
	case "kerberos", "custom", "pam", "digest", "digest-md5", "digest_md5":
		return "", fmt.Errorf("authentication mode %q is not supported by this version (supported: none, nosasl, ldap)", s)
	default:
		return "", fmt.Errorf("unknown authentication mode %q (use none, nosasl or ldap)", s)
	}
}

func normalizeTransport(s string) (hive.TransportMode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "binary":
		return hive.TransportBinary, nil
	case "http":
		return hive.TransportHTTP, nil
	default:
		return "", fmt.Errorf("unsupported transport mode %q (use binary or http)", s)
	}
}

func parseBoolSetting(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "1", "yes", "on":
		return true, nil
	case "false", "0", "no", "off":
		return false, nil
	default:
		return false, fmt.Errorf("expected true or false, got %q", s)
	}
}

func resolveProgress(mode string, silent bool) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", "auto":
		if silent {
			return false, nil
		}
		return isTerminal(os.Stderr), nil
	case "always", "on", "yes", "true":
		return !silent, nil
	case "never", "off", "no", "false":
		return false, nil
	default:
		return false, fmt.Errorf("unsupported progress mode %q (use auto, always or never)", mode)
	}
}

func defaultInitFiles(confDir string) []string {
	var paths []string
	var infos []os.FileInfo

	addIfExists := func(path string) {
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			return
		}
		for _, seen := range infos {
			if os.SameFile(seen, info) {
				return
			}
		}
		infos = append(infos, info)
		paths = append(paths, path)
	}

	if confDir != "" {
		addIfExists(filepath.Join(confDir, ".hiverc"))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		addIfExists(filepath.Join(home, ".hiverc"))
	}
	return paths
}

func parseURL(raw string) (*urlOptions, error) {
	raw = strings.TrimSpace(raw)
	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "jdbc:") {
		raw = raw[len("jdbc:"):]
	}
	schemeEnd := strings.Index(raw, "://")
	if schemeEnd < 0 {
		return nil, fmt.Errorf("invalid URL %q: missing scheme (use hive2:// or hive://)", raw)
	}
	scheme := strings.ToLower(raw[:schemeEnd])
	switch scheme {
	case "hive2", "hive":
	default:
		return nil, fmt.Errorf("unsupported URL scheme %q (use hive2:// or hive://)", raw[:schemeEnd])
	}

	rest := raw[schemeEnd+3:]
	authEnd := strings.IndexAny(rest, "/?;#")
	var authority, suffix string
	if authEnd < 0 {
		authority = rest
	} else {
		authority = rest[:authEnd]
		suffix = rest[authEnd:]
	}

	var userinfo, hostList string
	if at := strings.LastIndexByte(authority, '@'); at >= 0 {
		userinfo = authority[:at]
		hostList = authority[at+1:]
	} else {
		hostList = authority
	}

	hosts, firstHost, firstPort, err := parseURLHostList(hostList)
	if err != nil {
		return nil, fmt.Errorf("URL %q: %w", raw, err)
	}

	synthetic := scheme + "://"
	if userinfo != "" {
		synthetic += userinfo + "@"
	}
	synthetic += "placeholder"
	if suffix != "" && suffix[0] == ';' {
		synthetic += "/" + suffix
	} else {
		synthetic += suffix
	}
	u, err := url.Parse(synthetic)
	if err != nil {
		return nil, fmt.Errorf("invalid URL %q: %w", raw, err)
	}

	out := &urlOptions{
		host: firstHost,
		port: firstPort,
	}
	if len(hosts) > 1 {
		out.hosts = hosts
	}
	if u.User != nil {
		out.username = u.User.Username()
		if pass, ok := u.User.Password(); ok {
			out.password = pass
		}
	}

	applyParam := func(key, value string) error {
		lowerKey := strings.ToLower(key)
		switch {
		case lowerKey == "auth":
			out.auth = value
		case lowerKey == "user" || lowerKey == "username":
			out.username = value
		case lowerKey == "password":
			out.password = value
		case lowerKey == "hive.server2.proxy.user":
			out.proxyUser = value
		case lowerKey == "sasl.qop" || lowerKey == "saslqop":
			out.saslQop = value
		case lowerKey == "transportmode" || lowerKey == "transport.mode":
			if value != "" {
				if _, err := normalizeTransport(value); err != nil {
					return err
				}
				out.transport = value
			}
		case lowerKey == "httppath":
			out.httpPath = value
		case lowerKey == "ssl":
			if value != "" {
				b, err := parseBoolSetting(value)
				if err != nil {
					return fmt.Errorf("URL ssl: %w", err)
				}
				out.ssl = &b
			}
		case lowerKey == "servicediscoverymode":
			if value != "" && !strings.EqualFold(value, "none") {
				return fmt.Errorf("ZooKeeper service discovery is not supported; connect to a single HiveServer2 host or comma-separated host list")
			}
		case lowerKey == "zookeepernamespace":
			return fmt.Errorf("ZooKeeper service discovery is not supported; connect to a single HiveServer2 host or comma-separated host list")
		case lowerKey == "principal":
			return fmt.Errorf("Kerberos authentication is not supported by this version")
		case strings.HasPrefix(lowerKey, "hiveconf:"):
			out.hiveconf = append(out.hiveconf, key[len("hiveconf:"):]+"="+value)
		case strings.HasPrefix(lowerKey, "hivevar:"):
			out.hivevar = append(out.hivevar, key[len("hivevar:"):]+"="+value)
		}
		return nil
	}

	path := strings.TrimPrefix(u.Path, "/")
	parts := strings.Split(path, ";")
	if len(parts) > 0 {
		db, err := url.PathUnescape(parts[0])
		if err != nil {
			return nil, fmt.Errorf("invalid database in URL: %w", err)
		}
		out.database = db
	}
	for _, p := range parts[1:] {
		key, value, ok := strings.Cut(p, "=")
		if !ok {
			continue
		}
		if err := applyParam(strings.TrimSpace(key), strings.TrimSpace(value)); err != nil {
			return nil, err
		}
	}

	q := u.Query()
	for key, values := range q {
		value := ""
		if len(values) > 0 {
			value = values[len(values)-1]
		}
		if err := applyParam(strings.TrimSpace(key), strings.TrimSpace(value)); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func parseURLHostList(hostList string) (hosts []string, firstHost string, firstPort int, err error) {
	hostList = strings.TrimSpace(hostList)
	if hostList == "" {
		return nil, "", 0, fmt.Errorf("has no host")
	}
	rawParts := strings.Split(hostList, ",")
	hosts = make([]string, 0, len(rawParts))
	for i, part := range rawParts {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, "", 0, fmt.Errorf("empty host entry in host list")
		}
		h, p, err := splitHostOptionalPort(part)
		if err != nil {
			return nil, "", 0, err
		}
		if i == 0 {
			firstHost = h
			firstPort = p
		}
		if p != 0 {
			hosts = append(hosts, net.JoinHostPort(h, strconv.Itoa(p)))
		} else {
			hosts = append(hosts, h)
		}
	}
	return hosts, firstHost, firstPort, nil
}

func splitHostOptionalPort(entry string) (string, int, error) {
	if strings.HasPrefix(entry, "[") {
		if h, pStr, err := net.SplitHostPort(entry); err == nil {
			if h == "" {
				return "", 0, fmt.Errorf("empty host in %q", entry)
			}
			p, err := strconv.Atoi(pStr)
			if err != nil || p <= 0 || p > 65535 {
				return "", 0, fmt.Errorf("invalid port in URL: %q", pStr)
			}
			return h, p, nil
		}
		if strings.HasSuffix(entry, "]") {
			h := entry[1 : len(entry)-1]
			if h == "" {
				return "", 0, fmt.Errorf("empty host in %q", entry)
			}
			return h, 0, nil
		}
		return "", 0, fmt.Errorf("invalid host %q", entry)
	}
	if strings.Count(entry, ":") == 1 {
		h, pStr, err := net.SplitHostPort(entry)
		if err != nil || h == "" {
			return "", 0, fmt.Errorf("invalid host %q", entry)
		}
		p, err := strconv.Atoi(pStr)
		if err != nil || p <= 0 || p > 65535 {
			return "", 0, fmt.Errorf("invalid port in URL: %q", pStr)
		}
		return h, p, nil
	}
	if strings.Contains(entry, ":") {
		return "", 0, fmt.Errorf("invalid host %q (wrap IPv6 addresses in brackets)", entry)
	}
	return entry, 0, nil
}

func applyURLString(rawURL string, cfg *hive.Config, vars *variables, sessionConf map[string]string, saslQop *string, strictSaslQop bool) error {
	u, err := parseURL(rawURL)
	if err != nil {
		return err
	}
	if len(u.hosts) > 1 {
		cfg.Hosts = u.hosts
		cfg.Host = u.host
	} else {
		cfg.Hosts = nil
		if u.host != "" {
			cfg.Host = u.host
		}
		if u.port != 0 {
			cfg.Port = u.port
		}
	}
	if u.database != "" {
		cfg.Database = u.database
	}
	if u.username != "" {
		cfg.Username = u.username
	}
	if u.password != "" {
		cfg.Password = u.password
	}
	if u.proxyUser != "" {
		cfg.ProxyUser = u.proxyUser
	}
	if u.auth != "" {
		auth, err := normalizeAuth(u.auth)
		if err != nil {
			return fmt.Errorf("URL auth: %w", err)
		}
		cfg.Auth = auth
	}
	if u.transport != "" {
		mode, err := normalizeTransport(u.transport)
		if err != nil {
			return fmt.Errorf("URL transport: %w", err)
		}
		cfg.Transport = mode
	}
	if u.httpPath != "" {
		cfg.HTTPPath = u.httpPath
	}
	if u.ssl != nil {
		cfg.SSL = *u.ssl
	}
	if u.saslQop != "" {
		if strictSaslQop {
			if err := validateSaslQop(u.saslQop); err != nil {
				return fmt.Errorf("URL saslQop: %w", err)
			}
		}
		if saslQop != nil {
			*saslQop = u.saslQop
		}
	}
	if err := vars.add(u.hiveconf, vars.hiveconf); err != nil {
		return fmt.Errorf("URL hiveconf: %w", err)
	}
	if err := vars.add(u.hiveconf, sessionConf); err != nil {
		return fmt.Errorf("URL hiveconf: %w", err)
	}
	if err := vars.add(u.hivevar, vars.hivevar); err != nil {
		return fmt.Errorf("URL hivevar: %w", err)
	}
	return nil
}

func applyBeelineConnectionProps(props map[string]string, cfg *hive.Config, vars *variables, sessionConf map[string]string, saslQop *string) error {
	if len(props) == 0 {
		return nil
	}
	if rawURL := strings.TrimSpace(props["beeline.hs2.connection.url"]); rawURL != "" {
		if err := applyURLString(rawURL, cfg, vars, sessionConf, saslQop, false); err != nil {
			return err
		}
	}
	if rawHosts := strings.TrimSpace(props["beeline.hs2.connection.hosts"]); rawHosts != "" {
		hosts, firstHost, firstPort, err := parseURLHostList(rawHosts)
		if err != nil {
			return fmt.Errorf("beeline.hs2.connection.hosts: %w", err)
		}
		if len(hosts) > 1 {
			cfg.Hosts = hosts
			cfg.Host = firstHost
		} else {
			cfg.Hosts = nil
			cfg.Host = firstHost
			if firstPort != 0 {
				cfg.Port = firstPort
			}
		}
	}
	if v := strings.TrimSpace(props["beeline.hs2.connection.database"]); v != "" {
		cfg.Database = v
	}
	if v := strings.TrimSpace(props["beeline.hs2.connection.user"]); v != "" {
		cfg.Username = v
	}
	if v := strings.TrimSpace(props["beeline.hs2.connection.password"]); v != "" {
		cfg.Password = v
	}
	if v := strings.TrimSpace(props["beeline.hs2.connection.proxy.user"]); v != "" {
		cfg.ProxyUser = v
	}
	if v := strings.TrimSpace(props["beeline.hs2.connection.auth"]); v != "" {
		auth, err := normalizeAuth(v)
		if err != nil {
			return fmt.Errorf("beeline.hs2.connection.auth: %w", err)
		}
		cfg.Auth = auth
	}
	if v := strings.TrimSpace(props["beeline.hs2.connection.transportmode"]); v != "" {
		mode, err := normalizeTransport(v)
		if err != nil {
			return fmt.Errorf("beeline.hs2.connection.transportMode: %w", err)
		}
		cfg.Transport = mode
	}
	if v := strings.TrimSpace(props["beeline.hs2.connection.httppath"]); v != "" {
		cfg.HTTPPath = v
	}
	if v := strings.TrimSpace(props["beeline.hs2.connection.ssl"]); v != "" {
		b, err := parseBoolSetting(v)
		if err != nil {
			return fmt.Errorf("beeline.hs2.connection.ssl: %w", err)
		}
		cfg.SSL = b
	}
	if v := strings.TrimSpace(props["beeline.hs2.connection.saslqop"]); v != "" && saslQop != nil {
		*saslQop = v
	}
	if v := strings.TrimSpace(props["beeline.hs2.connection.hiveconf"]); v != "" {
		pairs := splitSemicolonPairs(v)
		if err := vars.add(pairs, vars.hiveconf); err != nil {
			return fmt.Errorf("beeline.hs2.connection.hiveconf: %w", err)
		}
		if err := vars.add(pairs, sessionConf); err != nil {
			return fmt.Errorf("beeline.hs2.connection.hiveconf: %w", err)
		}
	}
	if v := strings.TrimSpace(props["beeline.hs2.connection.hivevar"]); v != "" {
		pairs := splitSemicolonPairs(v)
		if err := vars.add(pairs, vars.hivevar); err != nil {
			return fmt.Errorf("beeline.hs2.connection.hivevar: %w", err)
		}
	}
	return nil
}

func splitSemicolonPairs(s string) []string {
	raw := strings.Split(s, ";")
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func isUsableBindHost(host string) bool {
	switch strings.TrimSpace(host) {
	case "", "0.0.0.0", "::", "[::]", "*":
		return false
	default:
		return true
	}
}

func validateSaslQop(qop string) error {
	switch strings.ToLower(strings.TrimSpace(qop)) {
	case "", "auth":
		return nil
	case "auth-int", "auth-conf":
		return fmt.Errorf("SASL QOP %q is not supported by this version (only auth is supported; use --transport http or configure auth QOP)", qop)
	default:
		return fmt.Errorf("unsupported SASL QOP %q (supported: auth)", qop)
	}
}

func normalizeOutputFormat(format string) string {
	f := strings.ToLower(strings.TrimSpace(format))
	if f == "md" {
		return "markdown"
	}
	return f
}

func isValidOutputFormat(format string) bool {
	switch format {
	case "table", "vertical", "markdown", "csv", "tsv", "dsv", "json", "jsonl":
		return true
	default:
		return false
	}
}

func parseMaxWidth(spec string) (width int, auto bool, err error) {
	s := strings.ToLower(strings.TrimSpace(spec))
	switch s {
	case "", "0", "off", "none", "false":
		return 0, false, nil
	case "auto", "terminal", "tty":
		return 0, true, nil
	default:
		n, convErr := strconv.Atoi(s)
		if convErr != nil || n < 0 {
			return 0, false, fmt.Errorf("expected auto, 0, or a positive integer, got %q", spec)
		}
		return n, false, nil
	}
}

// parseDSVDelimiter unescapes common C/shell escape sequences (\t, \xNN, \r,
// \n, \\, \0) so users can pass e.g. --delimiter-for-dsv '\x01' or '|'.
func parseDSVDelimiter(raw string) (string, error) {
	if raw == "" {
		return "", fmt.Errorf("delimiter for DSV must not be empty")
	}
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' || i+1 >= len(raw) {
			b.WriteByte(raw[i])
			continue
		}
		i++
		switch raw[i] {
		case '\\':
			b.WriteByte('\\')
		case 't':
			b.WriteByte('\t')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case '0':
			// Support \0 and octal \001..\377 up to 3 octal digits.
			end := i + 1
			for end < len(raw) && end < i+3 && raw[end] >= '0' && raw[end] <= '7' {
				end++
			}
			val, err := strconv.ParseUint(raw[i:end], 8, 8)
			if err != nil {
				return "", fmt.Errorf("invalid octal escape \\%s in DSV delimiter", raw[i:end])
			}
			b.WriteByte(byte(val))
			i = end - 1
		case 'x', 'X':
			if i+2 >= len(raw) {
				return "", fmt.Errorf("invalid hex escape in DSV delimiter %q", raw)
			}
			val, err := strconv.ParseUint(raw[i+1:i+3], 16, 8)
			if err != nil {
				return "", fmt.Errorf("invalid hex escape \\x%s in DSV delimiter", raw[i+1:i+3])
			}
			b.WriteByte(byte(val))
			i += 2
		default:
			b.WriteByte('\\')
			b.WriteByte(raw[i])
		}
	}
	if b.Len() == 0 {
		return "", fmt.Errorf("delimiter for DSV must not be empty")
	}
	return b.String(), nil
}

func lookupCaseInsensitive(m map[string]string, target string) (string, bool) {
	if v, ok := m[target]; ok {
		return v, true
	}
	for k, v := range m {
		if strings.EqualFold(k, target) {
			return v, true
		}
	}
	return "", false
}

func validateDelimiter(delimiter string) error {
	if strings.TrimSpace(delimiter) == "" {
		return fmt.Errorf("delimiter must not be empty")
	}
	if strings.ContainsAny(delimiter, " \t\r\n") {
		return fmt.Errorf("delimiter must not contain whitespace")
	}
	switch delimiter[0] {
	case '\'', '"', '`':
		return fmt.Errorf("delimiter must not start with a quote character")
	}
	if delimiter == "--" || strings.HasPrefix(delimiter, "/*") {
		return fmt.Errorf("delimiter %q conflicts with SQL comments", delimiter)
	}
	return nil
}

// resolveHighlight decides whether the REPL emits ANSI color escapes. "auto"
// honors NO_COLOR and TERM=dumb and requires a terminal on both ends.
func resolveHighlight(mode string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", "auto":
		if os.Getenv("NO_COLOR") != "" {
			return false, nil
		}
		if strings.EqualFold(os.Getenv("TERM"), "dumb") {
			return false, nil
		}
		return isTerminal(os.Stdin) && isTerminal(os.Stdout), nil
	case "always", "on", "yes":
		return true, nil
	case "never", "off", "no":
		return false, nil
	default:
		return false, fmt.Errorf("unsupported color mode %q (use auto, always or never)", mode)
	}
}

func promptPassword() (string, error) {
	fmt.Fprint(os.Stderr, "Password: ")
	data, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", fmt.Errorf("read password: %w", err)
	}
	return string(data), nil
}

func resolveHistoryFile(path string, disabled bool) string {
	if disabled {
		return ""
	}
	if path == "" {
		path = "~/.hive-go_history"
	}
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			path = filepath.Join(home, path[2:])
		}
	}
	return path
}
