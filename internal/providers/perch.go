package providers

// PerchCLIVersion is the version the official perchai-cli reports in its
// User-Agent. Read from the npm package (2.4.150) and from the desktop app's
// embedded runtime, which sets PERCH_CLI_VERSION from its own package.json.
//
// The server publishes a minimum client version (client_update_required) and
// treats an unversioned "perchai-cli/unknown" as an old build, so the lane
// reports a real one. Bump when the CLI publishes a new release.
const PerchCLIVersion = "2.4.150"

// PerchUserAgent is the exact User-Agent the CLI sends on every Perch request.
const PerchUserAgent = "perchai-cli/" + PerchCLIVersion

// PerchLocale is the x-perch-locale the CLI sends (i18n/ambient.ts: the CLI
// host always sends its locale; "en" is the default).
const PerchLocale = "en"
