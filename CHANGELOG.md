# Changelog

## 3.283.0 (2026-12-23)

### Features

- [cli] Report CLI and descendant working-set metrics through OpenTelemetry and Go execution traces [#26196](https://github.com/pulumi/pulumi/pull/26196)
- [cli] Embed provider checksums in SDKs with the experimental pulumi package gen-sdk --plugin-checksums flag [#26218](https://github.com/pulumi/pulumi/pull/26218)

### Bug Fixes

- [cli/display] Include policy violations in the `--json` output of `pulumi preview` and `pulumi up` [#26286](https://github.com/pulumi/pulumi/pull/26286)
- [programgen] Fix a panic in the PCL binder when the discriminator of a union input is not a string [#26130](https://github.com/pulumi/pulumi/pull/26130)
- [backend/service] Show the account-locked message from Pulumi Cloud instead of asking to log in again [#26194](https://github.com/pulumi/pulumi/pull/26194)
- [engine] Preserve provider plugin checksums for matching releases during updates [#26202](https://github.com/pulumi/pulumi/pull/26202)
- [backend/service] Remove the stored credentials for an account that Pulumi Cloud reports as locked [#26228](https://github.com/pulumi/pulumi/pull/26228)
- [auto/nodejs] Mark stack outputs that contain nested secrets as secret [#26231](https://github.com/pulumi/pulumi/pull/26231)
- [auto/python] Mark stack outputs that contain nested secrets as secret [#26232](https://github.com/pulumi/pulumi/pull/26232)
- [auto] Prevent stack names from redirecting stack settings reads and writes outside the workspace [#26248](https://github.com/pulumi/pulumi/pull/26248)
- [auto/python] Hide environment variable values when printing a workspace or stack [#26249](https://github.com/pulumi/pulumi/pull/26249)
- [cli] Prevent DNS rebinding attacks against the CLI profiling server [#26250](https://github.com/pulumi/pulumi/pull/26250)
- [cli/display] Redact secret archives in property diffs unless --show-secrets is enabled [#26251](https://github.com/pulumi/pulumi/pull/26251)
- [sdk/go] Return errors for unsupported tar entries and invalid file URIs when reading archives [#26266](https://github.com/pulumi/pulumi/pull/26266)
- [pkg] Fix schema binding taking exponential time on deeply nested required object types [#26267](https://github.com/pulumi/pulumi/pull/26267)
- [cli] Fix `pulumi stack output --shell` writing output names and typographic quotes to the script without escaping [#26268](https://github.com/pulumi/pulumi/pull/26268)
- [programgen/go] Escape logical names in generated Go programs [#26274](https://github.com/pulumi/pulumi/pull/26274)
- [cli] Restrict the view-trace web server to the loopback interface [#26284](https://github.com/pulumi/pulumi/pull/26284)
- [sdkgen/python] Accept nested outputs in arguments to Python output-versioned functions [#26305](https://github.com/pulumi/pulumi/pull/26305)
- [cli] Fix `pulumi policy new` resolving relative local template paths with `--dir` [#26309](https://github.com/pulumi/pulumi/pull/26309)
- [cli] Fix `pulumi new` resolving relative local template paths with `--dir` [#26310](https://github.com/pulumi/pulumi/pull/26310)

### Improvements

- [sdk/go] Improve the performance of registering resources and calling invokes [#26221](https://github.com/pulumi/pulumi/pull/26221)
- [cli] Add `--diff` to `pulumi stack history events --summary` to include per-property diffs [#26132](https://github.com/pulumi/pulumi/pull/26132)
## 3.282.0 (2026-12-20)

### Features

- [auto] Add `logout` to the generated automation APIs for NodeJS, Python and Go [#25037](https://github.com/pulumi/pulumi/pull/25037)
- [auto] Return JSON by default from most generated automation API commands that support it [#25661](https://github.com/pulumi/pulumi/pull/25661)
- [auto] Add `plugin` commands to the generated automation APIs [#26143](https://github.com/pulumi/pulumi/pull/26143)
- [auto] Add `policy` commands to the generated automation APIs [#26144](https://github.com/pulumi/pulumi/pull/26144)
- [auto] Add `package` commands to the generated automation APIs [#26145](https://github.com/pulumi/pulumi/pull/26145)
- [auto] Add `stack` commands to the generated automation APIs [#26146](https://github.com/pulumi/pulumi/pull/26146)

### Bug Fixes

- [cli/state] Fix `pulumi state rename` duplicating the `replaceWith` entries of other resources [#26225](https://github.com/pulumi/pulumi/pull/26225)
- [cli/new] Prompt before running local plugin executables declared in a template's Pulumi.yaml [#26158](https://github.com/pulumi/pulumi/pull/26158)
- [programgen/go] Fix invalid Go object literals for plain object properties [#26163](https://github.com/pulumi/pulumi/pull/26163)
- [engine] Read provider plugin checksums from saved stack state [#26187](https://github.com/pulumi/pulumi/pull/26187)
- [engine] Verify checksums when downloading providers on demand [#26199](https://github.com/pulumi/pulumi/pull/26199)
- [cli/display] Fix diffs revealing the names of properties nested inside secrets [#26193](https://github.com/pulumi/pulumi/pull/26193)
- [cli] Fix loading provider checksums from Pulumi.yaml project files [#26204](https://github.com/pulumi/pulumi/pull/26204)
- [cli/plugin] Record the last use of cached plugins that run through package installation, for example in `pulumi install`, `pulumi package` and `pulumi do` [#26216](https://github.com/pulumi/pulumi/pull/26216)
- [cli/env] Send the command and the detected AI agent in the User-Agent of `pulumi env` requests [#26214](https://github.com/pulumi/pulumi/pull/26214)
- [cli] Fix Pulumi Cloud requests failing when `AI_AGENT` contains control characters [#26215](https://github.com/pulumi/pulumi/pull/26215)

### Improvements

- [engine] Improve the performance of unmarshaling deeply nested property values [#26222](https://github.com/pulumi/pulumi/pull/26222)
- [sdk/python] Support ty as a Python project type checker [#25998](https://github.com/pulumi/pulumi/pull/25998)
- [cli/display] Include error messages in the `--output json` summary of failed `up`, `preview`, `refresh`, `destroy` and `import` operations [#26181](https://github.com/pulumi/pulumi/pull/26181)
- [backend/diy] Reduce the time to save and load checkpoints [#26185](https://github.com/pulumi/pulumi/pull/26185)
- [cli/engine] Improve the error message when an update plan file cannot be read [#26206](https://github.com/pulumi/pulumi/pull/26206)
- [cli/policy] Show `pulumi policy exception` in the `pulumi policy` command list [#26229](https://github.com/pulumi/pulumi/pull/26229)

### Miscellaneous

- [cli] Remove `PULUMI_NEO_SUMMARY_MODEL`. Pulumi Cloud ignores the model the CLI sends for Neo error summaries and chooses its own [#25923](https://github.com/pulumi/pulumi/pull/25923)
- [sdk/go] Redact secrets inside computed values in plaintext logs [#26198](https://github.com/pulumi/pulumi/pull/26198)
## 3.281.0 (2026-12-16)

### Features

- [sdk/go] Add `ID` to `policyx` policy args [#26014](https://github.com/pulumi/pulumi/pull/26014)
- [cli] Add experimental `pulumi agent` commands to manage agents, their tasks, and their automations in Pulumi Cloud [#25958](https://github.com/pulumi/pulumi/pull/25958)
- [auto] Add `org webhook` commands to the generated automation APIs for NodeJS, Python and Go [#25068](https://github.com/pulumi/pulumi/pull/25068)
- [cli] Add experimental `pulumi org start-trial` command to start a Pulumi Cloud trial for an organization [#25953](https://github.com/pulumi/pulumi/pull/25953)
- [cli] Add experimental `pulumi org invite` to invite people to a Pulumi Cloud organization by email [#26108](https://github.com/pulumi/pulumi/pull/26108)

### Bug Fixes

- [cli] Report that a stack has never been updated in `pulumi stack` and `pulumi stack output` when it has not been deployed [#25468](https://github.com/pulumi/pulumi/pull/25468)
- [cli/env] Explain AWS SSO OIDC network failures and timeouts in `pulumi env setup aws` in terms of the SSO region [#25694](https://github.com/pulumi/pulumi/pull/25694)
- [engine] Avoid saving resources with an empty ID to state, and keep them as pending operations instead [#25837](https://github.com/pulumi/pulumi/pull/25837)
- [cli/state] Fix `pulumi state move` failing the snapshot integrity check when a moved component is the parent of an explicit provider [#25853](https://github.com/pulumi/pulumi/pull/25853)
- [programgen] Fix splat expressions over optional lists and over lists of optional primitives [#25989](https://github.com/pulumi/pulumi/pull/25989)
- [cli/about] List each PULUMI_OPTION variable once in `pulumi about env` [#25996](https://github.com/pulumi/pulumi/pull/25996)
- [auto] Remove the `--preview-only` option, which always failed, from the generated `destroy`, `refresh` and `import` commands [#26141](https://github.com/pulumi/pulumi/pull/26141)
- [engine] Reject snapshots containing duplicate provider URN and ID pairs [#26068](https://github.com/pulumi/pulumi/pull/26068)
- [engine] Fix targeted update plans failing for resources with pending replacements [#26086](https://github.com/pulumi/pulumi/pull/26086)
- [cli] Include the target stack and preserve removal options in stack removal recovery commands [#26101](https://github.com/pulumi/pulumi/pull/26101)
- [sdk] Include the target stack in missing configuration recovery commands in Go, Node.js, and Python [#26103](https://github.com/pulumi/pulumi/pull/26103)
- [engine] Suppress secondary cancellation tracebacks after default provider failures [#26104](https://github.com/pulumi/pulumi/pull/26104)
- [cli/config] Include the target stack in recovery commands for missing provider configuration [#26115](https://github.com/pulumi/pulumi/pull/26115)
- [sdk/python] Avoid duplicate program-exit errors for Python RunError exceptions [#26105](https://github.com/pulumi/pulumi/pull/26105)
- [engine] Keep the cached mappings of two packages apart when both map the same source provider [#26106](https://github.com/pulumi/pulumi/pull/26106)
- [sdk/python] Hide internal loader tracebacks when reporting Python syntax errors [#26109](https://github.com/pulumi/pulumi/pull/26109)
- [cli/install] Report dependency installation failures once [#26114](https://github.com/pulumi/pulumi/pull/26114)
- [cli] Print the console URL and add --no-browser to skip opening a browser [#26117](https://github.com/pulumi/pulumi/pull/26117)
- [cli] Return an error when running pulumi console with a DIY backend [#26118](https://github.com/pulumi/pulumi/pull/26118)
- [sdk/nodejs] Serialize captured booleans and strings as literals instead of references to unrelated globals holding the same value [#26127](https://github.com/pulumi/pulumi/pull/26127)
- [sdkgen/python] Escape schema metadata written to the generated setup.py [#26139](https://github.com/pulumi/pulumi/pull/26139)
- [auto] Preserve leading dashes in Automation API arguments passed to the Pulumi CLI [#26150](https://github.com/pulumi/pulumi/pull/26150)
- [sdk/nodejs] Include npm packages named like Node.js built-in modules, such as `buffer` or `events`, in serialized function code paths [#26160](https://github.com/pulumi/pulumi/pull/26160)

### Improvements

- [cli/plugin] Suggest which credentials to set when downloading a plugin or template from a private Git repository fails authentication [#26026](https://github.com/pulumi/pulumi/pull/26026)
- [cli/env] Offer an Owner role in `pulumi env setup gcp` and `pulumi env setup azure` for Pulumi programs that manage IAM [#25966](https://github.com/pulumi/pulumi/pull/25966)
- [cli/display] Include per-property diffs in the resources listed by `--output json` when combined with `--diff` in `up`, `preview`, `destroy`, `refresh`, and `import` [#24296](https://github.com/pulumi/pulumi/pull/24296)
- [sdk/python] Support Pyrefly as a Python project type checker [#25997](https://github.com/pulumi/pulumi/pull/25997)
- [cli/config] Update salt length for the passphrase key derivation algorithm to 16 byte [#26075](https://github.com/pulumi/pulumi/pull/26075)
- [cli/config] Pin azkeyvault key versions, so key rotation doesn't break stacks [#26079](https://github.com/pulumi/pulumi/pull/26079)
## 3.280.0 (2026-12-09)

### Features

- [cli/policy] Publish the policy IDs that policy packs declare to Pulumi Cloud [#25936](https://github.com/pulumi/pulumi/pull/25936)
- [cli/import] Add `--strip-secrets` flag to `pulumi import` [#25984](https://github.com/pulumi/pulumi/pull/25984)
- [cli] Add `pulumi skill list` command [#26031](https://github.com/pulumi/pulumi/pull/26031)
- [cli] Add `pulumi skill get` command [#26032](https://github.com/pulumi/pulumi/pull/26032)
- [cli] Add `pulumi skill install` command [#26034](https://github.com/pulumi/pulumi/pull/26034)

### Bug Fixes

- [cli] Fix the access token link in the login prompt including a trailing colon [#26003](https://github.com/pulumi/pulumi/pull/26003)
- [cli] Fix `pulumi logs decrypt` and `pulumi logs share` failing with "bufio.Scanner: token too long" on log records larger than 64 KiB [#25748](https://github.com/pulumi/pulumi/pull/25748)
- [cli/env] Set `GOOGLE_PROJECT` to the GCP project ID instead of the project number in `pulumi env setup gcp`, and add `--project-id` to `pulumi env provider gcp-login` [#25738](https://github.com/pulumi/pulumi/pull/25738)
- [sdkgen/python] Fix Python doc references to output-only types so they name the output class instead of a missing `Args` class [#25917](https://github.com/pulumi/pulumi/pull/25917)
- [sdkgen/go] Fix Go doc references to function outputs so they name the `Result` type instead of the function [#25918](https://github.com/pulumi/pulumi/pull/25918)
- [sdk/python] Fix resource transforms dropping the dependencies of resource inputs [#25940](https://github.com/pulumi/pulumi/pull/25940)
- [sdk/go] Fix resource transforms dropping the dependencies of resource inputs [#25942](https://github.com/pulumi/pulumi/pull/25942)
- [sdk/python] Fix resource transforms dropping the `replace_with` resource option [#25945](https://github.com/pulumi/pulumi/pull/25945)
- [sdk/nodejs] Fix resource transforms dropping `hideDiffs` [#25943](https://github.com/pulumi/pulumi/pull/25943)
- [sdk/go] Fix resource transforms dropping `HideDiffs` [#25948](https://github.com/pulumi/pulumi/pull/25948)
- [sdk/python] Fix resource transforms dropping the `hide_diffs` resource option [#25946](https://github.com/pulumi/pulumi/pull/25946)
- [sdk/go] Fix resource transforms dropping `DeletedWith` [#25949](https://github.com/pulumi/pulumi/pull/25949)
- [sdk/go] Fix resource transforms dropping `ReplaceWith` [#25950](https://github.com/pulumi/pulumi/pull/25950)
- [sdk/go] Fix resource transforms dropping `ReplacementTrigger` [#25951](https://github.com/pulumi/pulumi/pull/25951)
- [cli/display] Fix raw color codes in the errored and awaiting counts of the `--diff` summary [#25954](https://github.com/pulumi/pulumi/pull/25954)
- [sdk/nodejs] Compile TypeScript component plugins with the `tsconfig.json` in the plugin directory instead of the one in the consuming project [#25995](https://github.com/pulumi/pulumi/pull/25995)
- [sdk/go] Stop the callback server on `Context.Close` so hooks and transforms no longer leak a listener per inline program run [#26010](https://github.com/pulumi/pulumi/pull/26010)
- [sdkgen/go] Fix Go SDKs for packages with a dash in their name failing to build [#26024](https://github.com/pulumi/pulumi/pull/26024)
- [sdkgen/go] Fix generated Go SDKs not compiling [#26025](https://github.com/pulumi/pulumi/pull/26025)
- [cli/display] Fix `pulumi preview` and `pulumi up` taking minutes to display large changed strings [#26050](https://github.com/pulumi/pulumi/pull/26050)
- [engine] Fix `--strict` targeted updates failing for untargeted resources with aliases [#26066](https://github.com/pulumi/pulumi/pull/26066)

### Improvements

- [cli] Show the environment, position and property path of ESC diagnostics when opening an environment fails [#26051](https://github.com/pulumi/pulumi/pull/26051)
- [cli] Show application registration locations and source context with resource failures [#25831](https://github.com/pulumi/pulumi/pull/25831)
- [sdk/python] Publish the Python SDK to PyPI with Trusted Publishing and attestations [#26038](https://github.com/pulumi/pulumi/pull/26038)
- [engine] Download the YAML language runtime on demand instead of bundling it with the CLI [#26058](https://github.com/pulumi/pulumi/pull/26058)
## 3.279.0 (2026-12-02)

### Features

- [cli] Show the Pulumi ESC hint a provider sends when dynamic credentials may help with a failure [#25807](https://github.com/pulumi/pulumi/pull/25807)
- [cli] Show occasional product hints at the end of commands, which can be turned off with `PULUMI_DISABLE_HINTS`, or one at a time with `PULUMI_SKIP_HINTS` [#25602](https://github.com/pulumi/pulumi/pull/25602)
- [cli] Suggest Pulumi Cloud drift detection when `pulumi refresh` finds drift [#25603](https://github.com/pulumi/pulumi/pull/25603)
- [cli/new] Suggest Pulumi agent skills after `pulumi new` when they aren't installed [#25829](https://github.com/pulumi/pulumi/pull/25829)
- [cli/env] Add `--output json` to `pulumi env set`, `pulumi env edit`, and `pulumi env version rollback`, which prints the change request ID and URL when used with `--draft` [#25708](https://github.com/pulumi/pulumi/pull/25708)
- [cli/import] Allow importing checkpoints directly, instead of just deployments [#25873](https://github.com/pulumi/pulumi/pull/25873)
- [cli/state] Show diff instead of the whole state in `pulumi state edit` [#25874](https://github.com/pulumi/pulumi/pull/25874)
- [cli/state] Add `--force` flag to `state move`, to allow moving resources to providers with different inputs [#25902](https://github.com/pulumi/pulumi/pull/25902)
- [cli/state] Allow wildcards in `state move` [#25909](https://github.com/pulumi/pulumi/pull/25909)
- [cli/state] Add `--exclude` flag to `state move` [#25910](https://github.com/pulumi/pulumi/pull/25910)

### Bug Fixes

- [cli/engine] Delete protected pending-delete dependents as part of the replacement chain instead of hanging when a delete-before-replace must delete them [#25916](https://github.com/pulumi/pulumi/pull/25916)
- [cli] Avoid reporting resource monitor shutdown as an additional error after a deployment failure [#25812](https://github.com/pulumi/pulumi/pull/25812)
- [pkg/testing] Fix intermittent `InstallDevReleases` failures for Go programs in ProgramTest [#25931](https://github.com/pulumi/pulumi/pull/25931)
- [backend/service] Persist pending operations, snippets, and extensions in checkpoints uploaded to Pulumi Cloud without journaling [#25868](https://github.com/pulumi/pulumi/pull/25868)
- [sdk/python] Fix serializing list inputs whose type is a union with `Any` [#25885](https://github.com/pulumi/pulumi/pull/25885)
- [cli/install] Stop `pulumi install` from reporting component providers as having exited prematurely [#25711](https://github.com/pulumi/pulumi/pull/25711)
- [cli/env] Redact secrets that span multiple lines in the output of `pulumi env run` [#25713](https://github.com/pulumi/pulumi/pull/25713)
- [sdkgen/python] Fix Python doc references to function inputs and outputs so they use the keyword argument and the real result class name [#25810](https://github.com/pulumi/pulumi/pull/25810)
- [sdk/nodejs] Fix resource source locations for anonymous Node.js stack frames and file URLs [#25851](https://github.com/pulumi/pulumi/pull/25851)
- [cli] Show the `Accept` header that `pulumi api` actually sends in `--verbose` and `--dry-run` output [#25854](https://github.com/pulumi/pulumi/pull/25854)
- [sdk/go] Fix source locations captured from Go programs built with `-trimpath` [#25867](https://github.com/pulumi/pulumi/pull/25867)
- [engine] Suppress duplicate shutdown errors from nested component providers [#25880](https://github.com/pulumi/pulumi/pull/25880)
- [sdk/go] Fix component providers failing with "unmarshaling value" when an input is unknown during preview and arrives as the plain unknown sentinel, such as after a resource transform [#25926](https://github.com/pulumi/pulumi/pull/25926)
- [engine] Fix source positions reported by SDKs on Windows [#25905](https://github.com/pulumi/pulumi/pull/25905)
- [engine] Fix source positions for projects opened through a symlink [#25927](https://github.com/pulumi/pulumi/pull/25927)
- [sdk/nodejs] Fix resource transforms dropping the dependencies of resource inputs [#25941](https://github.com/pulumi/pulumi/pull/25941)

### Improvements

- [cli/policy] Add the experimental `pulumi policy exception approval` commands to review requests for policy exceptions [#25789](https://github.com/pulumi/pulumi/pull/25789)
- [cli] Show the suggestion to debug failures with Neo as a product hint [#25836](https://github.com/pulumi/pulumi/pull/25836)
- [cli] Add support for Pulumi Cloud service principal access tokens to `pulumi whoami`, `pulumi about` and default organization resolution [#25791](https://github.com/pulumi/pulumi/pull/25791)
- [sdk/go] Honor `url.<base>.insteadOf` rules from the Git config when cloning Git packages [#25849](https://github.com/pulumi/pulumi/pull/25849)
- [engine] Add stack frame metadata [#25858](https://github.com/pulumi/pulumi/pull/25858)
- [sdk] Capture and label full stack traces in the Python, Go, and Node.js SDKs [#25897](https://github.com/pulumi/pulumi/pull/25897)
- [engine] Include resource source positions and stack traces in JSON diagnostics [#25896](https://github.com/pulumi/pulumi/pull/25896)
- [cli/install] Support `IdentityAgent` from the SSH config when cloning Git packages [#25920](https://github.com/pulumi/pulumi/pull/25920)

### Miscellaneous

- [sdk/dotnet] Upgrade dotnet to v3.121.0 [#25651](https://github.com/pulumi/pulumi/pull/25651)
- [hcl] Upgrade hcl to v0.20.5 [#25651](https://github.com/pulumi/pulumi/pull/25651)
- [java] Upgrade java to v1.40.5 [#25651](https://github.com/pulumi/pulumi/pull/25651)
## 3.278.0 (2026-11-25)

### Features

- [protobuf] Let providers send a product hint for a failure, starting with dynamic credentials [#25783](https://github.com/pulumi/pulumi/pull/25783)
- [cli] Add notifications from Pulumi after commands, which `pulumi notifications dismiss` hides and `PULUMI_HIDE_NOTIFICATIONS` turns off [#25686](https://github.com/pulumi/pulumi/pull/25686)

### Bug Fixes

- [sdk/nodejs] Flush OpenTelemetry traces when Node.js programs exit with errors [#25800](https://github.com/pulumi/pulumi/pull/25800)
- [cli/policy] Explain typos, unknown stacks, change request IDs and invalid flags in the experimental `pulumi policy exception` commands [#25736](https://github.com/pulumi/pulumi/pull/25736)
- [pkg] Render documentation references that fail to bind as their fallback name instead of the empty string, and add PackageReference.InterpretPulumiRefsWithDiagnostics, which returns the rendered text with its diagnostics rather than reporting one failed reference as an error for the whole string. Deprecate PackageReference.InterpretPulumiRefs in its favor [#24762](https://github.com/pulumi/pulumi/pull/24762)
- [sdk] Preserve caller registration stacks for child resources created or read by Python, Node.js, and Go component providers [#25754](https://github.com/pulumi/pulumi/pull/25754)
- [sdk] Capture source locations and caller stacks for Python, Node.js, and Go Invoke requests [#25755](https://github.com/pulumi/pulumi/pull/25755)
- [cli/engine] Avoid re-encrypting the in-memory snapshot on every step during preview, which also removes the need for `stack:encrypt` permission to run `pulumi preview` [#25793](https://github.com/pulumi/pulumi/pull/25793)
- [sdk/python] Suppress unhandled Python interruption tracebacks during update shutdown [#25769](https://github.com/pulumi/pulumi/pull/25769)
- [cli/display] Stop printing a `resource is awaiting` warning for each awaiting resource [#25775](https://github.com/pulumi/pulumi/pull/25775)
- [cli] Create the verbose log file in the temp directory with owner-only permissions [#25818](https://github.com/pulumi/pulumi/pull/25818)
- [cli] Allow programs up to five seconds to finish cleanup and flush telemetry after deployment errors [#25795](https://github.com/pulumi/pulumi/pull/25795)
- [engine] Fix the ordering of resource registration stack traces across provider calls [#25827](https://github.com/pulumi/pulumi/pull/25827)
- [sdk/nodejs] Stop including RPC response values in debug log messages, which could contain secret values in plaintext [#25834](https://github.com/pulumi/pulumi/pull/25834)
- [sdk/go] Keep unexported struct fields when resolving outputs, so `JSONMarshal` works with custom JSON marshalers [#25841](https://github.com/pulumi/pulumi/pull/25841)

### Improvements

- [cli/new] Offer to run the command a provider suggests, such as a cloud sign-in, when `pulumi new` finds missing or expired credentials [#25598](https://github.com/pulumi/pulumi/pull/25598)
- [cli/env] Offer to submit `pulumi env edit` changes as a change request when the environment requires approval [#24935](https://github.com/pulumi/pulumi/pull/24935)
- [cli/env] Rename `pulumi env change-request` to `pulumi env approval` and support environment open requests. `pulumi env change-request` is deprecated [#25473](https://github.com/pulumi/pulumi/pull/25473)
- [auto/nodejs] Expose `awaited` on `ResOpFailedEvent`, so an awaiting resource can be told apart from a failed one [#25776](https://github.com/pulumi/pulumi/pull/25776)
- [auto/python] Expose `awaited` on `ResOpFailedEvent`, so an awaiting resource can be told apart from a failed one [#25777](https://github.com/pulumi/pulumi/pull/25777)
- [sdk/go] Alias the update status, update result and API capability types in `apitype` to the Pulumi Cloud SDK [#25792](https://github.com/pulumi/pulumi/pull/25792)

### Miscellaneous

- [sdk/go] BREAKING - Return iter.Seq2 from property.Map.All, property.Map.AllStable, and property.Array.All, and rename property.Value.Secret to IsSecret [#25814](https://github.com/pulumi/pulumi/pull/25814)
## 3.277.0 (2026-11-18)

### Features

- [cli] Add a preview `pulumi delivery register` command that registers the Pulumi Delivery pipeline a program declares [#25729](https://github.com/pulumi/pulumi/pull/25729)
- [auto] Add `preview` to the generated automation APIs for NodeJS, Python and Go [#25054](https://github.com/pulumi/pulumi/pull/25054)
- [engine] Add a `CheckConfig2` method to the provider protocol, with request and response types of its own [#25670](https://github.com/pulumi/pulumi/pull/25670)
- [cli/state] Add `--parent` to `pulumi state move` to parent moved resources under a resource in the destination stack [#25697](https://github.com/pulumi/pulumi/pull/25697)
- [sdk/go] Add `Keys()` method to `property.Map` [#25712](https://github.com/pulumi/pulumi/pull/25712)

### Bug Fixes

- [cli/convert] Fix missing blank line in `pulumi convert --help` output between the target languages list and the example usage section [#22559](https://github.com/pulumi/pulumi/pull/22559)
- [engine] Report plan violations found while finalizing stack outputs instead of failing the update silently [#25629](https://github.com/pulumi/pulumi/pull/25629)
- [sdk/nodejs] Fix `up --plan` failing when a stack output is a whole resource [#25629](https://github.com/pulumi/pulumi/pull/25629)
- [cli/display] Fix tree renderer when installing plugins [#25655](https://github.com/pulumi/pulumi/pull/25655)
- [cli/package] Fix formatting of the `pulumi package publish` reference docs [#25695](https://github.com/pulumi/pulumi/pull/25695)
- [sdkgen/python] Emit the license as an SPDX string in generated pyproject.toml files [#25735](https://github.com/pulumi/pulumi/pull/25735)

### Improvements

- [cli/new] Make the project confirmation in the guided `pulumi new` flow easier to read [#25663](https://github.com/pulumi/pulumi/pull/25663)

### Miscellaneous

- [sdk/dotnet] Upgrade dotnet to v3.120.0 [#25751](https://github.com/pulumi/pulumi/pull/25751)
- [yaml] Upgrade yaml to v1.39.2 [#25751](https://github.com/pulumi/pulumi/pull/25751)
- [hcl] Upgrade hcl to v0.20.1 [#25751](https://github.com/pulumi/pulumi/pull/25751)
- [java] Upgrade java to v1.40.2 [#25751](https://github.com/pulumi/pulumi/pull/25751)
## 3.276.0 (2026-11-12)

### Features

- [auto] Add `destroy` to the generated automation APIs for NodeJS, Python and Go [#25053](https://github.com/pulumi/pulumi/pull/25053)
- [auto] Add `template` commands to the generated automation APIs for NodeJS, Python and Go [#25061](https://github.com/pulumi/pulumi/pull/25061)
- [auto] Add `insights` commands to the generated automation APIs for NodeJS, Python and Go [#25069](https://github.com/pulumi/pulumi/pull/25069)

### Bug Fixes

- [sdkgen/nodejs] Fix resource reference imports for modules with upper-case letters [#25599](https://github.com/pulumi/pulumi/pull/25599)
- [ci] Serialize prepare-release runs per version to prevent checksum/binary mismatches on draft releases [#25684](https://github.com/pulumi/pulumi/pull/25684)
## 3.275.0 (2026-11-12)

### Features

- [cli/policy] Add `--stacks` and `--accounts` to `pulumi policy group get` to list every member of a group, including those matched by its match rule [#25369](https://github.com/pulumi/pulumi/pull/25369)
- [auto] Add `login` to the generated automation APIs for NodeJS, Python and Go [#25051](https://github.com/pulumi/pulumi/pull/25051)
- [auto] Add `do` commands to the generated automation APIs for NodeJS, Python and Go [#25056](https://github.com/pulumi/pulumi/pull/25056)
- [auto] Add `template` commands to the generated automation APIs for NodeJS, Python and Go [#25061](https://github.com/pulumi/pulumi/pull/25061)
- [auto] Add `project` commands to the generated automation APIs for NodeJS, Python and Go [#25063](https://github.com/pulumi/pulumi/pull/25063)
- [auto] Add `deployment` commands to the generated automation APIs for NodeJS, Python and Go [#25070](https://github.com/pulumi/pulumi/pull/25070)
- [cli] Report operation activity and interactive prompts to terminals supporting the OSC 7501 Program Status Protocol [#25635](https://github.com/pulumi/pulumi/pull/25635)

### Bug Fixes

- [cli] Correct the `pulumi whoami` help text, which said a team token returns the organization name; it returns the team's service principal login [#25594](https://github.com/pulumi/pulumi/pull/25594)
- [cli/new] Ask for the stack name, template config, and package manager before creating any files in `pulumi new`, so cancelling leaves nothing behind [#25516](https://github.com/pulumi/pulumi/pull/25516)
- [cli/new] Fix guided `pulumi new` rejecting stack names with "no Pulumi.yaml project file found" on DIY backends [#25583](https://github.com/pulumi/pulumi/pull/25583)
- [cli/package] Fix a panic in `pulumi package remove` when no version is given [#25626](https://github.com/pulumi/pulumi/pull/25626)
- [cli/new] Stop asking for another stack name when the passphrase prompt is cancelled during `pulumi new` [#25514](https://github.com/pulumi/pulumi/pull/25514)
- [cli] Update outdated documentation links in CLI help text and output [#25537](https://github.com/pulumi/pulumi/pull/25537)
- [sdkgen/python] Fix a circular import when an object type references a resource in the same module [#25579](https://github.com/pulumi/pulumi/pull/25579)
- [sdk/nodejs] Fix command injection through Node.js version files when using language version tools [#25580](https://github.com/pulumi/pulumi/pull/25580)
- [cli/display] Avoid flickering when there are unchanged resources [#25581](https://github.com/pulumi/pulumi/pull/25581)
- [sdk/go] Allow prebuilt Go programs to run without the Go toolchain installed [#25585](https://github.com/pulumi/pulumi/pull/25585)
- [cli] Exit with code 3 from `pulumi api` commands when the access token is rejected [#25593](https://github.com/pulumi/pulumi/pull/25593)
- [cli] Fix the first stateful `pulumi do` command failing outside a project on backends that store stack config locally [#25595](https://github.com/pulumi/pulumi/pull/25595)
- [cli] Fix a panic when `PULUMI_OPTION_*` environment variables set `int32`, `int64`, `duration`, or delimiter flags, such as `PULUMI_OPTION_PARALLEL` [#25596](https://github.com/pulumi/pulumi/pull/25596)
- [cli/import] Print the generated program from `pulumi import` when a language also generates local SDK metadata, such as with `--from hcl` [#25615](https://github.com/pulumi/pulumi/pull/25615)
- [cli/import] Fix `pulumi import` failing to generate code for resources in indexed modules, such as those using `count` or `for_each` [#25616](https://github.com/pulumi/pulumi/pull/25616)

### Improvements

- [cli/policy] Show how many policies a policy group configures for each pack in `pulumi policy group get`, and list them with `--show-config` [#25369](https://github.com/pulumi/pulumi/pull/25369)
- [cli/new] Say that no project was created when `pulumi new` is cancelled at the project name or description prompt [#25513](https://github.com/pulumi/pulumi/pull/25513)
- [backend/diy] Warn when logging in with a relative path [#25586](https://github.com/pulumi/pulumi/pull/25586)

### Miscellaneous

- [backend/diy] Remove support for non-project mode stores [#25621](https://github.com/pulumi/pulumi/pull/25621)
- [sdk/dotnet] Upgrade dotnet to v3.118.0 [#25633](https://github.com/pulumi/pulumi/pull/25633)
## 3.274.1 (2026-11-05)

### Features

- [cli/policy] Add experimental `pulumi policy exception new`, `list`, `get` and `remove` commands to manage policy exceptions in Pulumi Cloud, hidden behind `PULUMI_EXPERIMENTAL` [#25417](https://github.com/pulumi/pulumi/pull/25417)
- [auto] Add `org member` commands to the generated automation APIs for NodeJS, Python and Go [#25064](https://github.com/pulumi/pulumi/pull/25064)
- [auto] Add `org role` commands to the generated automation APIs for NodeJS, Python and Go [#25067](https://github.com/pulumi/pulumi/pull/25067)

### Bug Fixes

- [cli/package] Support publishing npm packages with trusted publishing credentials [#24974](https://github.com/pulumi/pulumi/pull/24974)
- [cli] Allow a project config key named `secret`, which was rejected by Pulumi.yaml validation [#25536](https://github.com/pulumi/pulumi/pull/25536)
- [engine] Fix .NET resource transforms failing when reading secret inputs [#25569](https://github.com/pulumi/pulumi/pull/25569)
- [engine] Fix resource transforms adding unnecessary Output wrappers to objects with nested dependencies [#25568](https://github.com/pulumi/pulumi/pull/25568)
- [engine] Revert changes to only send inputs not state to provider reads [#25561](https://github.com/pulumi/pulumi/pull/25561)

### Improvements

- [cli/policy] Describe policy groups and issues in `pulumi policy` help [#25508](https://github.com/pulumi/pulumi/pull/25508)
- [cli/policy] Attach the ESC environments listed in the `--config` file in `pulumi policy enable` [#25395](https://github.com/pulumi/pulumi/pull/25395)
- [codegen/pcl] Print `syntax.Comment` and `syntax.TemplateDelimiter` trivia that tools build without source text [#25530](https://github.com/pulumi/pulumi/pull/25530)
- [sdk/python] Preserve argument types for functions decorated with pulumi.runtime.test [#25538](https://github.com/pulumi/pulumi/pull/25538)
- [sdk/python] Preserve value types and check key types when indexing Python Outputs [#25539](https://github.com/pulumi/pulumi/pull/25539)

### Miscellaneous

- [cli/neo] Update the Neo welcome logo and place the title and greeting below it [#25313](https://github.com/pulumi/pulumi/pull/25313)
- [pkg] Add an `environments` parameter to `httpstate/client.Client.ApplyPolicyPack` [#25395](https://github.com/pulumi/pulumi/pull/25395)
## 3.274.0 (2026-11-04)

### Features

- [cli/policy] Add `pulumi policy get` to show a policy pack's policies [#25297](https://github.com/pulumi/pulumi/pull/25297)
- [cli/policy] Add `--output json` to `pulumi policy publish`, `enable`, `disable`, `rm` and `validate-config`, and print the updated policy group after `enable` and `disable` [#25347](https://github.com/pulumi/pulumi/pull/25347)
- [cli/policy] Add `--stack-rule` and `--account-rule` to `pulumi policy group new` and `edit`, and show match rules in `policy group` console output [#25345](https://github.com/pulumi/pulumi/pull/25345)
- [cli/policy] Add `pulumi stack policy ls` to list the policy groups and policy packs that apply to a stack [#25345](https://github.com/pulumi/pulumi/pull/25345)
- [auto] Add `schema` commands to the generated automation APIs for NodeJS, Python and Go [#25058](https://github.com/pulumi/pulumi/pull/25058)
- [auto] Add `org usage` commands to the generated automation APIs for NodeJS, Python and Go [#25059](https://github.com/pulumi/pulumi/pull/25059)
- [auto] Add `api` commands to the generated automation APIs for NodeJS, Python and Go [#25060](https://github.com/pulumi/pulumi/pull/25060)
- [auto] Add `org audit-log` commands to the generated automation APIs for NodeJS, Python and Go [#25062](https://github.com/pulumi/pulumi/pull/25062)
- [cli/policy] Add `pulumi policy issue edit` to set the status, priority and assignee of a policy issue [#25334](https://github.com/pulumi/pulumi/pull/25334)
- [cli/policy] Add filter and sort flags to pulumi policy issue ls, and add pulumi policy issue export [#25333](https://github.com/pulumi/pulumi/pull/25333)
- [sdkgen/go] Generate `<Resource>Exists` functions that check whether a resource with a given ID exists without adopting it into the stack [#25326](https://github.com/pulumi/pulumi/pull/25326)
- [programgen/go] Support `resourceExists` in generated Go programs [#25326](https://github.com/pulumi/pulumi/pull/25326)
- [sdkgen/python] Generate static `exists` methods that check whether a resource with a given ID exists without adopting it into the stack [#25336](https://github.com/pulumi/pulumi/pull/25336)
- [programgen/python] Support `resourceExists` in generated Python programs [#25336](https://github.com/pulumi/pulumi/pull/25336)

### Bug Fixes

- [cli] Normalize backend URLs when logging in with OIDC [#25477](https://github.com/pulumi/pulumi/pull/25477)
- [sdk/python] Explain how to install missing Python dependencies when uv package discovery requires packaging [#25495](https://github.com/pulumi/pulumi/pull/25495)
- [sdk/nodejs] Restrict `@opentelemetry/api` to 1.9.x so package managers such as bun and pnpm no longer install 1.10.0, which the OpenTelemetry SDK 2.x packages do not support [#25444](https://github.com/pulumi/pulumi/pull/25444)
- [cli] Document PULUMI_FALLBACK_TO_STATE_SECRETS_MANAGER as the fix for secret decryption errors when running from a workspace without local stack configuration, such as the Automation API or a saved update plan applied from a different directory [#24535](https://github.com/pulumi/pulumi/pull/24535)
- [cli/stack] Load the `--copy-config-from` stack before `pulumi stack init` creates the new stack, so a source stack that does not exist no longer leaves an empty stack behind [#25421](https://github.com/pulumi/pulumi/pull/25421)
- [cli/config] Write block-style YAML when a CLI edit adds the first entry to an empty `{}` mapping in a stack or project file, instead of keeping the mapping on one line, as `pulumi env set` does [#25415](https://github.com/pulumi/pulumi/pull/25415)
- [cli] Report that Pulumi ESC requires Pulumi Cloud before attempting login on DIY backends [#25338](https://github.com/pulumi/pulumi/pull/25338)
- [engine] Preserve snapshot integrity when a protected resource has multiple pending-delete copies of its parent [#25384](https://github.com/pulumi/pulumi/pull/25384)
- [pcl] Send the `parent`, `version` and `pluginDownloadUrl` invoke options to the engine [#25403](https://github.com/pulumi/pulumi/pull/25403)
- [pcl] Fix `hideDiffs` to resolve both resource input and output properties [#25450](https://github.com/pulumi/pulumi/pull/25450)
- [engine] Use the explicit provider of a custom `parent` for an invoke that sets no `provider` [#25403](https://github.com/pulumi/pulumi/pull/25403)
- [cli/env] Show only environment change requests in `pulumi env change-request` commands [#25443](https://github.com/pulumi/pulumi/pull/25443)
- [pcl] Report a diagnostic instead of panicking when a block that requires labels has none [#25445](https://github.com/pulumi/pulumi/pull/25445)
- [engine] Fix invokes and calls of extension packages [#25478](https://github.com/pulumi/pulumi/pull/25478)
- [sdk/python] Select the provider for `pulumi.runtime.exists_resource` from its options and parent when no resource is given [#25336](https://github.com/pulumi/pulumi/pull/25336)
- [sdk/python] Fix `RecursionError` after creating many dynamic resources in one process [#25492](https://github.com/pulumi/pulumi/pull/25492)
- [cli] Print a message when the CLI downloads a language runtime [#25512](https://github.com/pulumi/pulumi/pull/25512)

### Improvements

- [cli/policy] Show each group's mode and Insights account count in `pulumi policy group ls`, including new `mode` and `numAccounts` keys in its JSON output [#25345](https://github.com/pulumi/pulumi/pull/25345)
- [cli/policy] Point agents to `pulumi policy group get`, `pulumi stack policy ls` and `pulumi policy issue ls` after `pulumi policy group ls` [#25345](https://github.com/pulumi/pulumi/pull/25345)
- [cli] Add credentials helpers for backend selection, HTTP authentication, and cloud credentials [#25260](https://github.com/pulumi/pulumi/pull/25260)
- [cli] Point AI agents that call policy endpoints through `pulumi api` to the matching `pulumi policy` command [#25455](https://github.com/pulumi/pulumi/pull/25455)
- [cli/policy] Add `--closed` to `pulumi policy issue ls`, and show priority, assignee, policy group and policy remediation details in `pulumi policy issue get` [#25295](https://github.com/pulumi/pulumi/pull/25295)
- [sdkgen] Reject schema property names that contain no ASCII letters, and warn on property names that collide after reduction to lower-case ASCII letters and digits [#25292](https://github.com/pulumi/pulumi/pull/25292)
- [sdk/go] Take the ID passed to `Context.ExistsResource` as a `StringInput`, since it is an import ID rather than a resource ID [#25326](https://github.com/pulumi/pulumi/pull/25326)
- [sdk/go] Add `config.Value.ToCoercedObject`, which returns a value with the typing `Map.Set` applies below the top level of a `--path` key [#25377](https://github.com/pulumi/pulumi/pull/25377)
- [cli] Highlight backtick-quoted commands in CLI error messages [#25432](https://github.com/pulumi/pulumi/pull/25432)
- [cli] Make `pulumi import --preview-only` emit the generated resource code [#25448](https://github.com/pulumi/pulumi/pull/25448)
- [engine] Add a `uses_output_values` flag on `RegisterResourceRequest` so SDKs can carry per-leaf dependency information inline as OutputValues instead of filling in a flat `propertyDependencies` map [#25464](https://github.com/pulumi/pulumi/pull/25464)
- [engine] Stop folding per-property dependencies into a resource's top-level `Dependencies` list after transforms run — `Dependencies` now reflects only the user's explicit `depends_on`, matching the behaviour already used for resources without transforms [#25472](https://github.com/pulumi/pulumi/pull/25472)
- [cli/policy] Return the full response from `pulumi policy issue get --output json`, with the issue under `policyIssue` [#25295](https://github.com/pulumi/pulumi/pull/25295)

### Miscellaneous

- [sdk/dotnet] Upgrade dotnet to v3.117.0 [#25501](https://github.com/pulumi/pulumi/pull/25501)
- [yaml] Upgrade yaml to v1.38.16 [#25501](https://github.com/pulumi/pulumi/pull/25501)
- [hcl] Upgrade hcl to v0.19.1 [#25501](https://github.com/pulumi/pulumi/pull/25501)
- [java] Upgrade java to v1.39.0 [#25501](https://github.com/pulumi/pulumi/pull/25501)
## 3.273.0 (2026-10-28)

### Features

- [auto] Add `up` to the generated automation APIs for NodeJS, Python and Go [#25055](https://github.com/pulumi/pulumi/pull/25055)
- [auto] Add `logs` commands to the generated automation APIs for NodeJS, Python and Go [#25065](https://github.com/pulumi/pulumi/pull/25065)
- [pcl] Add a `resourceExists` builtin that checks whether a resource with a given ID exists without adopting it into the stack [#25321](https://github.com/pulumi/pulumi/pull/25321)
- [sdkgen/nodejs] Generate static `exists` methods that check whether a resource with a given ID exists without adopting it into the stack [#25329](https://github.com/pulumi/pulumi/pull/25329)
- [programgen/nodejs] Support `resourceExists` in generated Node.js programs [#25329](https://github.com/pulumi/pulumi/pull/25329)

### Bug Fixes

- [backend/service] Link to the Pulumi Cloud console root instead of a page named after the user in `pulumi login`, `pulumi whoami --verbose`, and `pulumi about`, so the link no longer opens a Not Found page for users without an organization of that name [#25305](https://github.com/pulumi/pulumi/pull/25305)
- [cli/package] Print the Go import path of the generated SDK when the schema sets a Go module path or import base path [#25391](https://github.com/pulumi/pulumi/pull/25391)
- [programgen/go] Type `ApplyT` parameters over optional objects and enums as pointers [#25337](https://github.com/pulumi/pulumi/pull/25337)
- [pcl] Allow `length` of a conditional expression whose branches are `null` and a list [#25327](https://github.com/pulumi/pulumi/pull/25327)
- [programgen/nodejs,python] Parenthesize nested conditional expressions in generated TypeScript and Python programs [#25331](https://github.com/pulumi/pulumi/pull/25331)
- [cli] Make `pulumi login` in agent mode log in through the browser even when shared agent credentials are valid, instead of reusing the ephemeral agent account [#25349](https://github.com/pulumi/pulumi/pull/25349)
- [engine] Pass only inputs, not state, to the provider's `Read` when checking whether a resource exists [#25321](https://github.com/pulumi/pulumi/pull/25321)
- [programgen/go] Fix Go program generation for a tuple of optional strings [#25381](https://github.com/pulumi/pulumi/pull/25381)
- [cli/install] Stop the provider plugin that `pulumi install` starts for local SDK generation [#25392](https://github.com/pulumi/pulumi/pull/25392)
- [cli] Fix `pulumi package add` failing with "version must be provided when package supports packing" when a provider's schema omits its version [#25393](https://github.com/pulumi/pulumi/pull/25393)
- [cli/env] Show formatted diagnostics when `pulumi env open` or `pulumi env run` cannot evaluate an environment [#25397](https://github.com/pulumi/pulumi/pull/25397)
- [cli] Stop `pulumi whoami` from creating an agent account when not logged in [#25394](https://github.com/pulumi/pulumi/pull/25394)
- [pcl] Fix `hideDiffs` to resolve resource output properties instead of input properties [#25399](https://github.com/pulumi/pulumi/pull/25399)
- [cli/display] Fix secret maps and arrays leaking into JSON preview and update output [#25400](https://github.com/pulumi/pulumi/pull/25400)

### Improvements

- [cli/policy] Include match rules and empty fields in `pulumi policy group get`, `new`, and `edit` JSON output [#25416](https://github.com/pulumi/pulumi/pull/25416)
- [cli/policy] Deprecate `--entity-type` on `pulumi policy group new` in favor of `--mode` and stop showing entity type in `policy group` console output [#25416](https://github.com/pulumi/pulumi/pull/25416)
- [cli/policy] Use the API shape in `pulumi policy issue ls`, `pulumi policy issue get` and `pulumi policy compliance ls` JSON output [#25416](https://github.com/pulumi/pulumi/pull/25416)
- [cli] Remove the deprecated `pulumi watch` command [#25323](https://github.com/pulumi/pulumi/pull/25323)
- [cli] Remove the deprecated bare `pulumi logs` command [#25322](https://github.com/pulumi/pulumi/pull/25322)
- [cli] Stop automatically creating Pulumi Cloud accounts for AI agents unless `PULUMI_ENABLE_AUTOMATIC_AGENT_SIGNUP` is set [#25402](https://github.com/pulumi/pulumi/pull/25402)
- [sdk/go] Alias the policy API types in `apitype` to the Pulumi Cloud SDK, changing some of their field names and types to match it [#25416](https://github.com/pulumi/pulumi/pull/25416)

### Miscellaneous

- [sdk/dotnet] Upgrade dotnet to v3.115.0 [#25178](https://github.com/pulumi/pulumi/pull/25178)
- [yaml] Upgrade yaml to v1.38.12 [#25178](https://github.com/pulumi/pulumi/pull/25178)
- [hcl] Upgrade hcl to v0.18.6 [#25178](https://github.com/pulumi/pulumi/pull/25178)
- [java] Upgrade java to v1.37.7 [#25178](https://github.com/pulumi/pulumi/pull/25178)
- [sdk/dotnet] Upgrade dotnet to v3.116.0 [#25363](https://github.com/pulumi/pulumi/pull/25363)
- [yaml] Upgrade yaml to v1.38.13 [#25363](https://github.com/pulumi/pulumi/pull/25363)
- [hcl] Upgrade hcl to v0.18.8 [#25363](https://github.com/pulumi/pulumi/pull/25363)
- [sdk] Add managed ESC environment fields to apitypes [#25372](https://github.com/pulumi/pulumi/pull/25372)
- [sdk/go] Add `workspace.Environment.DefinitionNode` for stack-managed ESC environments [#25374](https://github.com/pulumi/pulumi/pull/25374)
- [sdk/dotnet] Upgrade dotnet to v3.116.2 [#25426](https://github.com/pulumi/pulumi/pull/25426)
- [yaml] Upgrade yaml to v1.38.15 [#25426](https://github.com/pulumi/pulumi/pull/25426)
- [hcl] Upgrade hcl to v0.19.0 [#25426](https://github.com/pulumi/pulumi/pull/25426)
- [java] Upgrade java to v1.38.0 [#25426](https://github.com/pulumi/pulumi/pull/25426)
## 3.272.0 (2026-10-22)

### Features

- [cli/display] Collapse policy violations that an exception exempts under `Policies:` into one line per policy, and add `--show-policy-exceptions` to `up` and `preview` to list them with their exceptions [#25290](https://github.com/pulumi/pulumi/pull/25290)
- [engine] Add an AwaitError provider protocol error indicating an operation needs to be awaited; the deployment continues, the resource's outputs are unknown, and the CLI exits with the dedicated ExitAwaitError code (10) [#25278](https://github.com/pulumi/pulumi/pull/25278)
- [cli/env] Add `pulumi env change-request` commands for working with change requests [#25122](https://github.com/pulumi/pulumi/pull/25122)

### Bug Fixes

- [cli] Name the directory searched in the `no Pulumi.yaml project file found` error of `pulumi preview`, `refresh`, `import`, `logs` and `install` instead of leaving it empty [#25187](https://github.com/pulumi/pulumi/pull/25187)
- [sdk] Keep the unknown outputs of remote components, such as those that depend on an awaiting or failed child, instead of resolving them as empty values [#25291](https://github.com/pulumi/pulumi/pull/25291)

### Improvements

- [cli/env] Use `--organization`/`-o` to select the organization in `pulumi env setup` commands [#25231](https://github.com/pulumi/pulumi/pull/25231)
- [engine] Return dry-run outputs to dependents of resources skipped under `--continue-on-error`, instead of failing their registrations [#25227](https://github.com/pulumi/pulumi/pull/25227)
## 3.271.0 (2026-10-21)

### Features

- [engine] Add an `id` field to `ReadResourceResponse` so providers can return a resolved id that differs from the one supplied on the request; SDKs now surface this id via `.id` and resolve it as unknown when empty during preview [#25228](https://github.com/pulumi/pulumi/pull/25228)
- [cli/policy] Create version 2 of the `--policy-pack-config` format, nesting policy configs under `policies` and adding an `exceptions` field [#25280](https://github.com/pulumi/pulumi/pull/25280)
- [cli/policy] Apply the policy exceptions Pulumi Cloud sends for required policy packs [#25284](https://github.com/pulumi/pulumi/pull/25284)
- [auto] Add `state` commands to the generated automation APIs for NodeJS, Python and Go [#25071](https://github.com/pulumi/pulumi/pull/25071)
- [auto] Add `env` commands to the generated automation APIs for NodeJS, Python and Go [#25073](https://github.com/pulumi/pulumi/pull/25073)

### Bug Fixes

- [engine] Skip the provider Read in preview when a read's dependency is being created or replaced, and return unknown outputs to the SDK [#25222](https://github.com/pulumi/pulumi/pull/25222)
- [cli] Fix `pulumi org audit-log` ignoring `--user` and `--event-type`, switch to the V2 audit log API, and add `--end-time` [#24665](https://github.com/pulumi/pulumi/pull/24665)
- [engine] Stop sending resource inputs as the `State` field of `Read` to providers; providers can now distinguish a user-driven `Get`/import from a refresh by whether `State` is populated [#24973](https://github.com/pulumi/pulumi/pull/24973)
- [engine] Redact secret values in invalid input diagnostics unless `--show-secrets` is passed [#24995](https://github.com/pulumi/pulumi/pull/24995)
- [pcl] Make the PCL interpreter's `lookup` return the default unchanged when the key is absent from a map [#25112](https://github.com/pulumi/pulumi/pull/25112)
- [sdk] Resolve the outputs of a resource that fails under `--continue-on-error` as unknown instead of failing them, so the rest of the program keeps running; `recover` no longer catches these failures [#25168](https://github.com/pulumi/pulumi/pull/25168)
- [sdk] Resolve the outputs of a read that fails under `--continue-on-error` as unknown instead of as known empty values [#25169](https://github.com/pulumi/pulumi/pull/25169)
- [sdk/python] Fix false missing-argument errors from ty on Output.apply and other Output methods [#25181](https://github.com/pulumi/pulumi/pull/25181)
- [sdk/nodejs] Support single-member enums and `as const` objects in Node.js component inputs and outputs [#25273](https://github.com/pulumi/pulumi/pull/25273)

### Improvements

- [cli/new] Stop suggesting `pulumi new` in the first-login welcome message when the login was started by `pulumi new` [#25257](https://github.com/pulumi/pulumi/pull/25257)
- [protobuf] Pass a mapper target to language hosts in `GenerateProgram` and `GenerateProject` requests [#25277](https://github.com/pulumi/pulumi/pull/25277)
## 3.270.0 (2026-10-16)

### Bug Fixes

- [cli/env] Fix `pulumi env edit`, `env set`, `env rm` and `env provider` overwriting changes made after they read the environment; on a conflict, `env edit` reopens the editor with your edits and the current definition, and the others fail [#24983](https://github.com/pulumi/pulumi/pull/24983)
- [cli] Report an unknown drift status in `pulumi stack drift status` when drift detection has never run [#25172](https://github.com/pulumi/pulumi/pull/25172)
## 3.269.0 (2026-10-16)

### Features

- [sdk] Add runtime functions to the Go, Node.js and Python SDKs that check whether a resource with a given ID exists without adopting it into the stack [#24808](https://github.com/pulumi/pulumi/pull/24808)
- [engine] Negotiate OutputValues on Call so SDKs receive per-value return dependencies [#25017](https://github.com/pulumi/pulumi/pull/25017)
- [auto] Add `convert` to the generated automation APIs for NodeJS, Python and Go [#25050](https://github.com/pulumi/pulumi/pull/25050)
- [auto] Add `refresh` to the generated automation APIs for NodeJS, Python and Go [#25052](https://github.com/pulumi/pulumi/pull/25052)
- [auto] Add `about` commands to the generated automation APIs for NodeJS, Python and Go [#25066](https://github.com/pulumi/pulumi/pull/25066)
- [auto] Add `config` commands to the generated automation APIs for NodeJS, Python and Go [#25072](https://github.com/pulumi/pulumi/pull/25072)

### Bug Fixes

- [pcl] Accept a `lookup` default of any type and type the result as the unification of the element type and the default [#24771](https://github.com/pulumi/pulumi/pull/24771)
- [pcl] Report a missing `lookup` default at bind time instead of failing when the program runs [#24772](https://github.com/pulumi/pulumi/pull/24772)
- [pcl] Accept a tuple literal that holds an output where a function or property expects the input form of a tuple, such as `length([secret(x)])` [#24782](https://github.com/pulumi/pulumi/pull/24782)
- [pcl] Fix a panic in the PCL interpreter's `entries` built-in on a map whose values have different shapes or on an empty map [#24783](https://github.com/pulumi/pulumi/pull/24783)
- [cli/policy] Fix `pulumi policy group edit` so that it adds and removes stacks, Policy Packs, and Insights accounts [#24996](https://github.com/pulumi/pulumi/pull/24996)
- [pcl] Stop lifting a prompt operand's type-conversion wrapper into an unnecessary apply, which produced invalid Go code [#25021](https://github.com/pulumi/pulumi/pull/25021)
- [cli/new] Fix switching template source when prefixes match [#25087](https://github.com/pulumi/pulumi/pull/25087)
- [cli] Redact secrets carried on output values in plaintext log output and in `pulumi logs share` [#25092](https://github.com/pulumi/pulumi/pull/25092)
- [cli/new] Fix template fetching when changing branches [#25088](https://github.com/pulumi/pulumi/pull/25088)
- [cli] Log in through the browser on `pulumi login` in agent mode instead of creating a new agent account [#25107](https://github.com/pulumi/pulumi/pull/25107)
- [programgen/go] Remove redundant `ToIDOutput().ToStringOutput()` conversions when passing resource IDs to string inputs [#25101](https://github.com/pulumi/pulumi/pull/25101)
- [programgen/go] Type object literals of outputs as `pulumi.StringMap` and friends so they compile and export without a cast [#25108](https://github.com/pulumi/pulumi/pull/25108)
- [cli/neo] Honor optional refresh settings in agent previews without persisting refreshed state [#25117](https://github.com/pulumi/pulumi/pull/25117)
- [cli] Stop finished download and unpack progress bars from reappearing below later output, such as the `pulumi new` success message [#25150](https://github.com/pulumi/pulumi/pull/25150)
- [sdk/python] Fix `Output.recover` failing to catch faults that arrive through `apply` or after the program body has returned [#25164](https://github.com/pulumi/pulumi/pull/25164)
- [pcl] Recover from failed function calls with `recover` in the PCL interpreter [#25167](https://github.com/pulumi/pulumi/pull/25167)
- [pcl] Check assignability of recursive types, such as a schema object that nests itself, without overflowing the stack [#25176](https://github.com/pulumi/pulumi/pull/25176)
- [pcl] Fix `Equals` on recursive object types that differ under a cycle [#25177](https://github.com/pulumi/pulumi/pull/25177)
- [backend/diy] Only create the PostgreSQL state table when it doesn't already exist, so roles with read-only access to the table can use the backend [#25217](https://github.com/pulumi/pulumi/pull/25217)
- [codegen/go] Fix Go program generation for `split` and string `length` so they produce compilable, Unicode-correct code [#25214](https://github.com/pulumi/pulumi/pull/25214)

### Improvements

- [cli/env] Add `--reason` to `pulumi env` commands that support `--draft` to set the change request description [#24936](https://github.com/pulumi/pulumi/pull/24936)
- [engine] Download the Java language runtime on demand instead of bundling it with the CLI [#25205](https://github.com/pulumi/pulumi/pull/25205)
- [cli/policy] Run OPA policy packs through the `pulumi-language-opa` language plugin, which the CLI downloads on demand, and stop falling back to a `pulumi-analyzer-policy-<runtime>` plugin for policy packs whose runtime has no language plugin [#24784](https://github.com/pulumi/pulumi/pull/24784)
- [cli/new] Mark npm as the recommended package manager when prompting in `pulumi new` [#25098](https://github.com/pulumi/pulumi/pull/25098)
- [sdk/go] Make `IDInput` and `URNInput` satisfy `StringInput`, and `AssetInput` and `ArchiveInput` satisfy `AssetOrArchiveInput` [#25101](https://github.com/pulumi/pulumi/pull/25101)
- [cli/new] Skip the package manager prompt for new Node.js projects when only one package manager is installed [#25151](https://github.com/pulumi/pulumi/pull/25151)
- [cli/new] Use pip without prompting for a toolchain in `pulumi new` when neither Poetry nor uv is installed [#25158](https://github.com/pulumi/pulumi/pull/25158)
- [cli] Make `pulumi watch` error by default before its removal [#25202](https://github.com/pulumi/pulumi/pull/25202)
- [cli] Make `pulumi logs` error by default before its removal [#25201](https://github.com/pulumi/pulumi/pull/25201)
## 3.268.0 (2026-10-07)

### Features

- [engine] Negotiate OutputValues on Invoke so SDKs can pass dependency-carrying values in `args` and receive them in the response, and providers can process them, gated by a new `accepts_outputs_in_invoke` handshake capability [#24953](https://github.com/pulumi/pulumi/pull/24953)
- [auto] Add `version` to the generated automation APIs for NodeJS, Python and Go [#24990](https://github.com/pulumi/pulumi/pull/24990)
- [auto] Add `whoami` to the generated automation APIs for NodeJS, Python and Go [#25024](https://github.com/pulumi/pulumi/pull/25024)
- [auto] Add `install` to the generated automation APIs for NodeJS, Python and Go [#25038](https://github.com/pulumi/pulumi/pull/25038)

### Bug Fixes

- [engine] Restore elided asset contents from prior state when a provider echoes assets back from refresh or update [#24570](https://github.com/pulumi/pulumi/pull/24570)
- [engine] Apply resource transforms declared on an ancestor component to resources parented under a resource read [#24689](https://github.com/pulumi/pulumi/pull/24689)
- [pcl] Unify two recursive object types, or a map with an object, to the same finite type on every run instead of overflowing the stack or picking a different type each time [#24805](https://github.com/pulumi/pulumi/pull/24805)
- [sdkgen/nodejs] Link `@pulumi/pulumi` types in generated docs to their TypeDoc pages instead of missing anchors [#24928](https://github.com/pulumi/pulumi/pull/24928)
- [engine] Fix snapshot integrity error when untargeted steps change dependencies in the program [#24801](https://github.com/pulumi/pulumi/pull/24801)
- [sdk/nodejs] Dynamic providers now fall back to the `inputs` field of a `Read` request when `properties` is empty, so `Get` continues to work after the engine stops duplicating inputs into state [#24977](https://github.com/pulumi/pulumi/pull/24977)
- [sdk/python] Dynamic providers now fall back to the `inputs` field of a `Read` request when `properties` is empty, so `Get` continues to work after the engine stops duplicating inputs into state [#24977](https://github.com/pulumi/pulumi/pull/24977)
- [cli/package] Download plugins from Git repositories whose version tags have no `v` prefix [#24986](https://github.com/pulumi/pulumi/pull/24986)
- [engine] Fix a language host process leak when the schema loader boots a plugin that runs in a language host [#25002](https://github.com/pulumi/pulumi/pull/25002)
- [sdkgen] Reject schemas that define a resource named `provider` in the root module through `moduleFormat`, instead of panicking during SDK generation [#25020](https://github.com/pulumi/pulumi/pull/25020)
- [engine] Shut down plugins in parallel to avoid timeouts [#25026](https://github.com/pulumi/pulumi/pull/25026)
- [cli/plugin] Fix plugin checksum verification rejecting valid downloads over HTTP/1.1 and ignoring data at the end of the archive [#25032](https://github.com/pulumi/pulumi/pull/25032)
- [cli/new] Fix spurious provider "exited prematurely" error from the `pulumi new` credentials check, which no longer has a timeout [#25030](https://github.com/pulumi/pulumi/pull/25030)
- [auto] Fix project settings in projects that live in symlinked directories [#25046](https://github.com/pulumi/pulumi/pull/25046)

### Improvements

- [backend/service] Send the W3C `traceparent` header on Pulumi Cloud API calls when `--otel-traces` is set [#25009](https://github.com/pulumi/pulumi/pull/25009)

### Miscellaneous

- [java] Upgrade java to v1.37.4 [#25027](https://github.com/pulumi/pulumi/pull/25027)
- [yaml] Upgrade yaml to v1.38.9 [#25027](https://github.com/pulumi/pulumi/pull/25027)
- [hcl] Upgrade hcl to v0.18.4 [#25027](https://github.com/pulumi/pulumi/pull/25027)
- [sdk/dotnet] Upgrade dotnet to v3.114.2 [#25034](https://github.com/pulumi/pulumi/pull/25034)
## 3.267.0 (2026-10-01)

### Bug Fixes

- [cli/new] Fix concurrent `pulumi new` runs failing to clone the templates repository [#24939](https://github.com/pulumi/pulumi/pull/24939)
- [sdk/python] Fix `pulumi install` for Python plugins and policy packs that use the uv toolchain and a `[build-system]` table [#24951](https://github.com/pulumi/pulumi/pull/24951)
## 3.266.0 (2026-09-30)

### Bug Fixes

- [sdk/go] Use an explicit provider for resources from an extension package, instead of falling back to a default provider [#24702](https://github.com/pulumi/pulumi/pull/24702)
- [sdk/python] Use an explicit provider for resources from an extension package, instead of falling back to a default provider [#24702](https://github.com/pulumi/pulumi/pull/24702)
- [pcl] Order the members of a union type by a fixed structural order rather than by their printed form, so that a recursive object type prints all of its properties and diagnostics list union members consistently [#24804](https://github.com/pulumi/pulumi/pull/24804)
- [cli/new] Avoid printing the provider docs link twice in the `pulumi new` credentials warning [#24925](https://github.com/pulumi/pulumi/pull/24925)

### Improvements

- [cli/neo] Report the console URL and update identifiers in `pulumi neo` pulumi_preview/pulumi_up tool results [#24721](https://github.com/pulumi/pulumi/pull/24721)
- [sdkgen] Support `#/provider` doc references in schema descriptions [#24918](https://github.com/pulumi/pulumi/pull/24918)

### Miscellaneous

- [sdk/go] Remove `workspace.Credentials.AccessTokens` and read stored logins only from the `accounts` object of `credentials.json` [#24922](https://github.com/pulumi/pulumi/pull/24922)
- [sdk/dotnet] Upgrade dotnet to v3.114.1 [#24926](https://github.com/pulumi/pulumi/pull/24926)
- [java] Upgrade java to v1.37.3 [#24926](https://github.com/pulumi/pulumi/pull/24926)
- [yaml] Upgrade yaml to v1.38.8 [#24926](https://github.com/pulumi/pulumi/pull/24926)
- [hcl] Upgrade hcl to v0.18.3 [#24926](https://github.com/pulumi/pulumi/pull/24926)
## 3.265.0 (2026-09-25)

### Features

- [cli/auth] Add `pulumi logout --all --delete-credentials-key` to delete the key that encrypts stored credentials from the OS credential store [#24764](https://github.com/pulumi/pulumi/pull/24764)

### Bug Fixes

- [programgen/python] Generate valid Python for output-dependent resource ranges [#24474](https://github.com/pulumi/pulumi/pull/24474)
- [cli/policy] Recover from partial installs & wait for parallel installs [#24705](https://github.com/pulumi/pulumi/pull/24705)
- [cli/install] Cancel cross-process waits with Ctrl-C [#24711](https://github.com/pulumi/pulumi/pull/24711)
- [engine] Report `Unknown=true` on the `ReadResourceResponse` when a Read is skipped because one of its dependencies failed during a `--continue-on-error` update, so SDKs can propagate unknowns to dependents rather than treating empty outputs as real [#24747](https://github.com/pulumi/pulumi/pull/24747)
- [cli/auth] Keep encrypted credentials in other `PULUMI_HOME` directories readable after `pulumi logout --all` or `pulumi login` in one of them [#24764](https://github.com/pulumi/pulumi/pull/24764)
- [engine] Report `Unknown=true` on the register response when an Import step is skipped because one of its dependencies failed during a `--continue-on-error` update, so SDKs propagate unknowns to dependents rather than treating empty outputs as real [#24774](https://github.com/pulumi/pulumi/pull/24774)
- [sdkgen/nodejs] Fix generated Node.js SDK compilation for self-referencing resource inputs [#24752](https://github.com/pulumi/pulumi/pull/24752)
- [pcl] Fix a panic when a PCL program indexes a tuple literal with an index equal to its length [#24755](https://github.com/pulumi/pulumi/pull/24755)
- [pcl] Fix a binder panic on nested tuple literals of different shapes, and unify collection literals that hold different constants into one collection type so they can be iterated [#24756](https://github.com/pulumi/pulumi/pull/24756)
- [pcl] Fix the `length` built-in in the PCL interpreter to accept objects and maps [#24757](https://github.com/pulumi/pulumi/pull/24757)
- [pcl] Add the `range` built-in to the PCL interpreter [#24758](https://github.com/pulumi/pulumi/pull/24758)
- [pcl] Type `min` and `max` as number when any argument is a non-integer literal [#24759](https://github.com/pulumi/pulumi/pull/24759)
- [pcl] Report an error when a number or bool literal is assigned to a property whose schema constant or enum does not admit it [#24761](https://github.com/pulumi/pulumi/pull/24761)
- [pcl] Report a type mismatch on a resource input property that the resource does not also declare as an output [#24765](https://github.com/pulumi/pulumi/pull/24765)
- [pcl] Allow a resource to be assigned to a plain property typed as a reference to its resource type [#24763](https://github.com/pulumi/pulumi/pull/24763)
- [pcl] Type a quoted string with no interpolation as a constant so string constants and string enums are validated at bind time [#24766](https://github.com/pulumi/pulumi/pull/24766)
- [programgen] Fix `length` on output values in generated programs, and count the keys of maps and objects in generated Node.js programs [#24757](https://github.com/pulumi/pulumi/pull/24757)
- [sdk/go] Fix policy analyzer config schema serialization for Go analyzers [#24775](https://github.com/pulumi/pulumi/pull/24775)
- [programgen] Fill the lists that `range` produces in Node.js programs [#24758](https://github.com/pulumi/pulumi/pull/24758)
- [pcl] Fix PCL type conversion checks whose result depended on whether the same types had been unified first [#24793](https://github.com/pulumi/pulumi/pull/24793)
- [sdk/nodejs] Fix closure serialization for `__importStar`-wrapped cached modules [#24797](https://github.com/pulumi/pulumi/pull/24797)

### Improvements

- [pcl] Name the constant or the enum members a resource property admits when a literal does not match it [#24770](https://github.com/pulumi/pulumi/pull/24770)
- [cli/install] Authenticode-sign the Windows CLI and language host binaries [#24785](https://github.com/pulumi/pulumi/pull/24785)
## 3.264.0 (2026-09-23)

### Features

- [sdk/python] Add component state migration callbacks to ResourceOptions [#24331](https://github.com/pulumi/pulumi/pull/24331)
- [cli/deployment] Allow `pulumi deployment settings edit` to configure git authentication, dependency caching, template sources and drift remediation [#24528](https://github.com/pulumi/pulumi/pull/24528)
- [cli/deployment] Allow `pulumi deployment settings edit` to configure tag triggers, review stack labels and the version control integration [#24527](https://github.com/pulumi/pulumi/pull/24527)
- [backend/service] Enable component state migrations for Pulumi Cloud updates using journal v2 [#24458](https://github.com/pulumi/pulumi/pull/24458)
- [sdk/go] Add component state migration callbacks to resource options [#24519](https://github.com/pulumi/pulumi/pull/24519)
- [sdk/nodejs] Add component state migration callbacks to resource options [#24715](https://github.com/pulumi/pulumi/pull/24715)

### Bug Fixes

- [sdk/python] Discover plugins from the current uv workspace member’s dependencies [#24706](https://github.com/pulumi/pulumi/pull/24706)
- [cli] Suppress the Neo diagnostic help prompt for informational messages [#24743](https://github.com/pulumi/pulumi/pull/24743)
- [cli] Run the `pulumi new` credentials preflight for parameterized providers [#24669](https://github.com/pulumi/pulumi/pull/24669)
- [cli/env] Reference `pulumi env` rather than the retired standalone `esc` CLI in `pulumi env` messages and help text [#24699](https://github.com/pulumi/pulumi/pull/24699)
- [cli/deployment] Allow `pulumi deployment settings edit` to move a stack configured against a repository URL onto a version control integration [#24529](https://github.com/pulumi/pulumi/pull/24529)
- [cli/deployment] Stop `pulumi deployment settings get` padding its output for labels it does not print [#24448](https://github.com/pulumi/pulumi/pull/24448)
- [sdk/go] Serialize ESC boolean schemas as their equivalent object forms (`{}` for "always", `{"not":{}}` for "never") instead of bare JSON booleans, so schema-carrying payloads are valid instances of the OpenAPI models that describe them [#24613](https://github.com/pulumi/pulumi/pull/24613)
- [sdk/go] Run Go policy remediations only at the `remediate` enforcement level [#24647](https://github.com/pulumi/pulumi/pull/24647)
- [engine] Avoid trying to delete resources `PendingReplacement` [#24588](https://github.com/pulumi/pulumi/pull/24588)
- [backend/diy] Fix path handling with absolute paths [#24628](https://github.com/pulumi/pulumi/pull/24628)
- [pkg] Interpret documentation references on lazily-loaded packages after they are fully bound, and resolve references to members that have not been loaded yet [#24682](https://github.com/pulumi/pulumi/pull/24682)
- [engine] Update the partially created resource instead of creating another one when an `OnError` hook retries a create [#24684](https://github.com/pulumi/pulumi/pull/24684)
- [engine] Preserve root-first state ordering between chained state migration callbacks [#24695](https://github.com/pulumi/pulumi/pull/24695)
- [sdk/go] Propagate the `dependsOn` resource option on `ReadResource` calls [#24725](https://github.com/pulumi/pulumi/pull/24725)
- [pcl] Propagate the `dependsOn` resource option on `read` blocks [#24725](https://github.com/pulumi/pulumi/pull/24725)
- [cli/neo] Skip the redundant preview step when `pulumi neo` runs the `pulumi_up` tool [#24719](https://github.com/pulumi/pulumi/pull/24719)
- [sdkgen/go] Set the default plugin version when the schema sets a Go language option [#24733](https://github.com/pulumi/pulumi/pull/24733)
- [cli/package] Stop leaking package processes from `pulumi package get-schema` [#24741](https://github.com/pulumi/pulumi/pull/24741)
- [cli] Remove the prompt to create a first project after an interactive login [#24742](https://github.com/pulumi/pulumi/pull/24742)
- [engine] When a Read is skipped because one of its dependencies failed during a `--continue-on-error` update, return the resource's last-known outputs to the SDK if it is already present in state, rather than an empty output map [#24745](https://github.com/pulumi/pulumi/pull/24745)

### Improvements

- [backend/service] Improve startup performance [#24417](https://github.com/pulumi/pulumi/pull/24417)
- [sdk/go] Remove `policyx.ResourceValidationArgs.DryRun` as it was never correctly set [#24673](https://github.com/pulumi/pulumi/pull/24673)
- [engine] Report planned and applied state migrations through user-facing diagnostics [#24713](https://github.com/pulumi/pulumi/pull/24713)
- [cli] Make all commands start slightly faster [#24736](https://github.com/pulumi/pulumi/pull/24736)

### Miscellaneous

- [engine] Retire the SKIP value from the RegisterResourceResponse.Result protobuf enum; dependency-skipped resources now report FAIL to the SDK, which matches how every language SDK already interpreted SKIP [#24688](https://github.com/pulumi/pulumi/pull/24688)
- [java] Upgrade java to v1.37.2 [#24729](https://github.com/pulumi/pulumi/pull/24729)
- [hcl] Upgrade hcl to v0.18.1 [#24729](https://github.com/pulumi/pulumi/pull/24729)
- [yaml] Upgrade yaml to v1.38.7 [#24735](https://github.com/pulumi/pulumi/pull/24735)
- [hcl] Upgrade hcl to v0.18.2 [#24735](https://github.com/pulumi/pulumi/pull/24735)
- [sdk/dotnet] Upgrade dotnet to v3.114.0 [#24737](https://github.com/pulumi/pulumi/pull/24737)
- [yaml] Upgrade yaml to v1.38.7 [#24737](https://github.com/pulumi/pulumi/pull/24737)
- [hcl] Upgrade hcl to v0.18.2 [#24737](https://github.com/pulumi/pulumi/pull/24737)
## 3.263.0 (2026-09-16)

### Bug Fixes

- [cli/deployment] Stop `pulumi deployment settings edit` overwriting the source of stacks that use a provider other than GitHub, take `--path-filter` once per filter rather than splitting it on commas, and report an unconfigured stack from `get` instead of failing [#24526](https://github.com/pulumi/pulumi/pull/24526)
- [engine] Fix remote component provider state migrations being skipped when the caller also supplies migrations [#24620](https://github.com/pulumi/pulumi/pull/24620)
- [engine] Forward caller error hooks to remote component providers [#24622](https://github.com/pulumi/pulumi/pull/24622)
- [cli/do] Error sooner if string values can't be cast to numeric/boolean inputs [#24643](https://github.com/pulumi/pulumi/pull/24643)
- [build] Restore pr#<number> based downloads [#24649](https://github.com/pulumi/pulumi/pull/24649)
- [sdk/nodejs] Fix a panic in the pnpm package manager when `pnpm config get allowBuilds` prints `null` [#24674](https://github.com/pulumi/pulumi/pull/24674)

### Improvements

- [cli] Document automatic plugin installation and list the valid KIND values in `pulumi plugin install --help` [#24630](https://github.com/pulumi/pulumi/pull/24630)
- [cli/plugin] Describe what `pulumi plugin ls` does and does not list in its help text [#24631](https://github.com/pulumi/pulumi/pull/24631)
- [cli] Reframe `pulumi plugin` help around automatic plugin installation and link the plugin-authoring docs [#24632](https://github.com/pulumi/pulumi/pull/24632)
- [cli] Protect resources retained by `pulumi state promote` so a subsequent update cannot delete them before the generated code is added to the program [#24640](https://github.com/pulumi/pulumi/pull/24640)
- [cli/env] Prompt for the ESC project and environment names in `pulumi env setup`, ask how to authenticate before choosing an access level, and print a success message when setup completes [#24662](https://github.com/pulumi/pulumi/pull/24662)

### Miscellaneous

- [java] Upgrade java to v1.37.1 [#24659](https://github.com/pulumi/pulumi/pull/24659)
- [hcl] Upgrade hcl to v0.18.0 [#24659](https://github.com/pulumi/pulumi/pull/24659)
- [yaml] Upgrade yaml to v1.38.6 [#24661](https://github.com/pulumi/pulumi/pull/24661)
- [sdk/dotnet] Upgrade dotnet to v3.113.3 [#24672](https://github.com/pulumi/pulumi/pull/24672)
## 3.262.0 (2026-09-10)

### Features

- [engine] Support importing a `pulumi:index:Stash` resource. The stash adopts the given id and holds a null value, and the program's configured input then applies as an update [#24544](https://github.com/pulumi/pulumi/pull/24544)

### Bug Fixes

- [auto/go] Match wrapped errors in the Automation API error predicates, and unwrap the underlying cause [#24197](https://github.com/pulumi/pulumi/pull/24197)
- [cli/deployment] Stop `pulumi deployment settings edit` clearing settings it was not asked to change, let `--branch` and `--commit` replace one another rather than be combined, and reject `--oidc-*-clear=false` instead of ignoring it [#24525](https://github.com/pulumi/pulumi/pull/24525)
- [cli] Re-validate an agent account claim marked unavailable instead of trusting the stale marker forever [#24495](https://github.com/pulumi/pulumi/pull/24495)
- [cli] Verify TLS certificates when downloading a template from a URL outside the configured service [#24504](https://github.com/pulumi/pulumi/pull/24504)
- [engine] Propagate --target-dependents and --exclude-dependents through resources read with .get() [#24538](https://github.com/pulumi/pulumi/pull/24538)
- [engine] Run state migrations for aliased remote components [#24545](https://github.com/pulumi/pulumi/pull/24545)
- [engine] Sort resources deterministically when repairing a snapshot [#24551](https://github.com/pulumi/pulumi/pull/24551)
- [engine] Fix state migration ordering for components interleaved with other resources [#24552](https://github.com/pulumi/pulumi/pull/24552)
- [sdk] Allow Automation API project settings to use any language runtime [#24559](https://github.com/pulumi/pulumi/pull/24559)
- [engine] Redact secret property values in `violates plan` error messages unless `--show-secrets` is passed [#24567](https://github.com/pulumi/pulumi/pull/24567)
- [cli] Treat a resource provider attached through PULUMI_DEBUG_PROVIDERS as installed, so package installation does not try to download it [#24572](https://github.com/pulumi/pulumi/pull/24572)
- [cli] Install the packages a local plugin directory requires before the plugin is installed and run [#24576](https://github.com/pulumi/pulumi/pull/24576)
- [engine] Avoid a deadlock when a resource provider asks the engine to load another plugin while it boots [#24571](https://github.com/pulumi/pulumi/pull/24571)
- [engine] Allow component state migrations to split managed state using compatible existing resource identities [#24582](https://github.com/pulumi/pulumi/pull/24582)
- [sdk/go] Allow outputs and prompt values to be marshalled into fields typed as input interfaces, such as pulumi.StringInput [#24577](https://github.com/pulumi/pulumi/pull/24577)
- [backend/diy] Make sure `disableSSL` doesn't override explicitly specified protocols [#24593](https://github.com/pulumi/pulumi/pull/24593)
- [cli] Fix `pulumi install` for a project that requires a resource provider attached through PULUMI_DEBUG_PROVIDERS [#24604](https://github.com/pulumi/pulumi/pull/24604)
- [cli] Resolve a project's relative plugin and package paths against the project directory when a plugin starts from a subdirectory of the project [#24596](https://github.com/pulumi/pulumi/pull/24596)
- [sdk/go] Report the source position of the user code that calls a generated resource getter instead of the getter body [#24602](https://github.com/pulumi/pulumi/pull/24602)
- [engine] Normalize successor references between chained component state migration callbacks [#24598](https://github.com/pulumi/pulumi/pull/24598)
- [cli/new] Error out on ambiguous template names instead of failing silently [#24607](https://github.com/pulumi/pulumi/pull/24607)

### Improvements

- [cli/plugin] Correct `pulumi plugin rm` help text to note that the CLI re-downloads removed plugins automatically [#24618](https://github.com/pulumi/pulumi/pull/24618)
- [cli] Add `--filter` to `pulumi api list` to filter endpoints by keyword [#24594](https://github.com/pulumi/pulumi/pull/24594)
- [cli/new] Warn in interactive `pulumi new` when cloud credentials are missing or invalid for providers that opt in via the new `validateCredentialsOnNew` and `configurationDocsUrl` schema fields [#24456](https://github.com/pulumi/pulumi/pull/24456)
- [sdk/nodejs] Add helper methods to transform ResourceOptions to InvokeOptions [#24534](https://github.com/pulumi/pulumi/pull/24534)
- [cli] Read stack outputs for stack references through the Pulumi Cloud stack outputs endpoint when the service advertises it, instead of exporting the whole deployment [#24554](https://github.com/pulumi/pulumi/pull/24554)
- [sdkgen/python] Replace parver with packaging in generated Python SDKs [#24585](https://github.com/pulumi/pulumi/pull/24585)
- [ci] Skip the unconsumed release-binary rebuild on pull requests [#24595](https://github.com/pulumi/pulumi/pull/24595)
- [engine] Run provider configuration as part of provider create steps so errors are returned associated with the provider resource, not the first resource that uses it [#24556](https://github.com/pulumi/pulumi/pull/24556)
- [backend/service] Improve error messages if default org is invalid [#24605](https://github.com/pulumi/pulumi/pull/24605)

### Miscellaneous

- [sdk/dotnet] Upgrade dotnet to v3.113.2 [#24590](https://github.com/pulumi/pulumi/pull/24590)
- [java] Upgrade java to v1.37.0 [#24590](https://github.com/pulumi/pulumi/pull/24590)
- [hcl] Upgrade hcl to v0.17.0 [#24590](https://github.com/pulumi/pulumi/pull/24590)
## 3.261.0 (2026-09-02)

### Features

- [engine] Support state migration callbacks on resource registrations [#24328](https://github.com/pulumi/pulumi/pull/24328)
- [cli/env] Add `pulumi env setup {aws,azure,gcp}` to configure cloud OIDC trust and create the ESC environments that use it [#23911](https://github.com/pulumi/pulumi/pull/23911)

### Bug Fixes

- [engine] Report a clear error instead of panicking when the stack's state contains a custom resource with no ID [#24438](https://github.com/pulumi/pulumi/pull/24438)
- [cli] Show the agent account's claim URL instead of an inaccessible View Live link when running on ephemeral agent credentials [#24476](https://github.com/pulumi/pulumi/pull/24476)
- [pcl] Fix a crash when binding a schema property with an integer constant value [#24480](https://github.com/pulumi/pulumi/pull/24480)
- [cli/policy] Avoid hanging when policy pack fails to start up [#24492](https://github.com/pulumi/pulumi/pull/24492)
- [pkg/testing] Fix ProgramTest for providers whose Go module or NuGet package has a double-digit major version [#24499](https://github.com/pulumi/pulumi/pull/24499)
- [sdk] Fix serialization of secret unknowns in NodeJS, Python and PCL [#24500](https://github.com/pulumi/pulumi/pull/24500)
- [engine] Ignore internal property keys (those starting with an underscore) when generating and checking update plans [#24532](https://github.com/pulumi/pulumi/pull/24532)

### Improvements

- [sdkgen] Generate precise Python output types for discriminated unions. An array of a union was typed `Sequence[Any]` and a scalar union `Any`, while the matching getters on the generated Args classes were already typed [#24485](https://github.com/pulumi/pulumi/pull/24485)
- [sdk/python] Resolve a union value to its member by matching the value's wire shape, so unions whose members carry no constant properties serialize and translate with the right member's property names [#24484](https://github.com/pulumi/pulumi/pull/24484)
- [sdkgen/python] Accept a generated output type wherever the classes-and-dicts input types accept its Args class or TypedDict, so a resource's output can be passed to another resource's input without a type error [#24507](https://github.com/pulumi/pulumi/pull/24507)
- [engine] Send previously persisted outputs to a provider's Check on update, gated by a new sends_old_outputs_to_check handshake capability [#24524](https://github.com/pulumi/pulumi/pull/24524)
- [sdk/python] Add helper methods to transform ResourceOptions to InvokeOptions [#24533](https://github.com/pulumi/pulumi/pull/24533)

### Miscellaneous

- [java] Upgrade java to v1.36.3 [#24509](https://github.com/pulumi/pulumi/pull/24509)
- [yaml] Upgrade yaml to v1.38.5 [#24509](https://github.com/pulumi/pulumi/pull/24509)
- [sdk/dotnet] Upgrade dotnet to v3.113.1 [#24512](https://github.com/pulumi/pulumi/pull/24512)
## 3.260.0 (2026-08-28)

### Features

- [cli/deployment] Make `pulumi deployment settings get` render every source kind and show environment variable values, changing the `--output=json` shape of `environmentVariables` from a list of names to a list of objects [#24284](https://github.com/pulumi/pulumi/pull/24284)
- [sdk/go] Support Go 1.27 [#24401](https://github.com/pulumi/pulumi/pull/24401)
- [cli/state] Add `pulumi state promote` to turn stateful snippets into Pulumi program code [#24453](https://github.com/pulumi/pulumi/pull/24453)

### Bug Fixes

- [engine] Replace resources whose deletedWith target is being replaced, instead of leaving them orphaned in state [#23818](https://github.com/pulumi/pulumi/pull/23818)
- [sdk/python] Serialize typed object stack outputs with their wire-format (camelCase) property names, matching other language SDKs [#24246](https://github.com/pulumi/pulumi/pull/24246)
- [cli/neo] Cancelling a task now interrupts a running local tool call instead of waiting for it to finish [#24268](https://github.com/pulumi/pulumi/pull/24268)
- [programgen/python] Access schema properties whose names contain hyphens as attributes under their Python names instead of subscripting [#24300](https://github.com/pulumi/pulumi/pull/24300)
- [programgen/go] Generate valid struct field names for properties whose names contain hyphens [#24300](https://github.com/pulumi/pulumi/pull/24300)
- [sdkgen/nodejs] Quote property names that are not legal identifiers (e.g. kebab-case) in generated declarations and use bracket access for them [#24300](https://github.com/pulumi/pulumi/pull/24300)
- [cli/neo] Cancelling a local tool call no longer leaves the TUI stuck on "Thinking..." with input blocked [#24318](https://github.com/pulumi/pulumi/pull/24318)
- [sdk/go] Use resolved environment names when evaluating ESC imports [#24375](https://github.com/pulumi/pulumi/pull/24375)
- [codegen/pcl] Allow output-typed values for the id attribute of a read resource [#24386](https://github.com/pulumi/pulumi/pull/24386)
- [sdkgen/nodejs] Register resolvers for output-only properties in generated Resource.get so they resolve as unknown during preview when the id is unknown [#24386](https://github.com/pulumi/pulumi/pull/24386)
- [engine] Avoid replacing imported resources when an input changes from plain to a secret or output-wrapped value with the same inner value [#24387](https://github.com/pulumi/pulumi/pull/24387)
- [backend/diy] Keep DIY backend stacks readable when checkpoint compression transitions fail [#24383](https://github.com/pulumi/pulumi/pull/24383)
- [cli/stack] Give a clearer error message when selecting a stack by name outside a directory with a Pulumi.yaml project file [#24394](https://github.com/pulumi/pulumi/pull/24394)
- [sdk/python] Propagate runtime context across thread boundaries [#24403](https://github.com/pulumi/pulumi/pull/24403)
- [programgen/python] Name plain function input object types without the Args suffix, matching the name the generated SDK exports [#24440](https://github.com/pulumi/pulumi/pull/24440)
- [cli/new] Reject zip template entries that resolve outside the extraction directory [#24447](https://github.com/pulumi/pulumi/pull/24447)
- [cli/package] Keep a package's pluginDownloadURL in SDKs regenerated by `pulumi install` [#24432](https://github.com/pulumi/pulumi/pull/24432)
- [sdk/python] Preserve all providers passed to remote components in Python programs [#24443](https://github.com/pulumi/pulumi/pull/24443)
- [sdkgen] Apply schema defaults to generated Python and Node.js function inputs [#24452](https://github.com/pulumi/pulumi/pull/24452)
- [programgen/python] Mark required component inputs as required in generated Python TypedDicts [#24459](https://github.com/pulumi/pulumi/pull/24459)
- [programgen/python] Add type annotations for config variables default values coming from invokes [#24464](https://github.com/pulumi/pulumi/pull/24464)
- [programgen/python] Generate valid Python when a component with inputs instantiates another component [#24466](https://github.com/pulumi/pulumi/pull/24466)
- [cli/neo] Stop the running local tool immediately when a Neo task is cancelled and report it as cancelled [#24470](https://github.com/pulumi/pulumi/pull/24470)
- [programgen/python] Support final argument expansion for min and max in Python programs [#24471](https://github.com/pulumi/pulumi/pull/24471)

### Improvements

- [cli] Treat adjacent character swaps as a single typo when suggesting commands [#23899](https://github.com/pulumi/pulumi/pull/23899)
- [sdk/python] Correctly resolve discriminated unions by their tag [#24352](https://github.com/pulumi/pulumi/pull/24352)
- [sdk/python] Allow transforms to be mocked [#24406](https://github.com/pulumi/pulumi/pull/24406)
- [sdk/nodejs] Allow transforms to be mocked [#24415](https://github.com/pulumi/pulumi/pull/24415)
- [sdk/go] Allow transforms to be mocked [#24416](https://github.com/pulumi/pulumi/pull/24416)
- [sdkgen] Allow hyphens in the member segment of tokens, so resource, object type and function names can be kebab-case [#24440](https://github.com/pulumi/pulumi/pull/24440)
- [cli] Print secret provider information with other stack information [#24430](https://github.com/pulumi/pulumi/pull/24430)
- [auto/python] Allow `refresh`, `preview_refresh`, and `preview_destroy` to request rich diffs [#24445](https://github.com/pulumi/pulumi/pull/24445)
- [engine] Cache provider mapping results on disk so repeated plans do not boot a provider to re-fetch an unchanged mapping [#24462](https://github.com/pulumi/pulumi/pull/24462)
- [sdk/python] Improve stack traces for providers [#24465](https://github.com/pulumi/pulumi/pull/24465)

### Miscellaneous

- [sdk/dotnet] Upgrade dotnet to v3.113.0 [#24441](https://github.com/pulumi/pulumi/pull/24441)
- [java] Upgrade java to v1.36.2 [#24441](https://github.com/pulumi/pulumi/pull/24441)
- [yaml] Upgrade yaml to v1.38.4 [#24441](https://github.com/pulumi/pulumi/pull/24441)
## 3.259.0 (2026-08-20)

### Features

- [cli/new] Show a single confirmation of project, stack, and config defaults in interactive `pulumi new` instead of prompting for each value [#24223](https://github.com/pulumi/pulumi/pull/24223)
- [cli] Introduce `PULUMI_DEFAULT_ORGANIZATION` to be able to set the default org [#24384](https://github.com/pulumi/pulumi/pull/24384)

### Bug Fixes

- [cli/stack] Announce `Created stack` when creating a stack against the Pulumi Cloud backend [#24280](https://github.com/pulumi/pulumi/pull/24280)
- [cli] Retry `pulumi neo` cancellation requests that the service rejects and keep Esc responsive instead of showing "Cancelling..." forever [#24267](https://github.com/pulumi/pulumi/pull/24267)
- [cli/import] Generate a component resource definition when importing local components [#24294](https://github.com/pulumi/pulumi/pull/24294)
- [auto/nodejs] Remove Node.js Automation API output buffer limit [#24333](https://github.com/pulumi/pulumi/pull/24333)
- [sdk/go] Always emit the `value` and `environment` keys when serializing `esc.Value` and `esc.Range`, matching the fields the ESC OpenAPI contract marks required [#24346](https://github.com/pulumi/pulumi/pull/24346)
- [engine] Fix the engine returning extension package refs for non-parameterised packages against the same base [#24347](https://github.com/pulumi/pulumi/pull/24347)
- [cli/neo] Fix approval replies and mode changes being silently dropped when the outbound event queue is full [#24370](https://github.com/pulumi/pulumi/pull/24370)
- [codegen/go] Fix nondeterministic Go program codegen for objects that mix null and typed properties [#24366](https://github.com/pulumi/pulumi/pull/24366)
- [cli/do] Keep snippets when delete fails, so delete can be retried [#24271](https://github.com/pulumi/pulumi/pull/24271)
- [cli/package] Report every schema validation error when `pulumi package add` fails to bind a package schema [#24367](https://github.com/pulumi/pulumi/pull/24367)
- [programgen/python] Fix casing of local component outputs [#24379](https://github.com/pulumi/pulumi/pull/24379)
- [cli/policy] Make `policy group ls` respect the default org [#24385](https://github.com/pulumi/pulumi/pull/24385)

### Improvements

- [cli] Explain which state backend `pulumi login` failed against, where that backend was configured, and how to change it [#24322](https://github.com/pulumi/pulumi/pull/24322)
- [backend/diy] Report the state backend URL as configured when it cannot be opened, adding the resolved form when normalization changed it, and name a local path a state directory rather than a bucket [#24335](https://github.com/pulumi/pulumi/pull/24335)
- [sdkgen/python] Type constant properties as Literal[value] instead of their primitive type [#24358](https://github.com/pulumi/pulumi/pull/24358)
- [cli/plugin] Add `--parallel` flag to `pulumi plugin install` [#24369](https://github.com/pulumi/pulumi/pull/24369)
- [cli] Fix progress bar rendering for parallel plugin installs [#24372](https://github.com/pulumi/pulumi/pull/24372)
## 3.258.0 (2026-08-17)

### Features

- [cli] Add opt-in encryption of stored credentials with a key protected by the operating system, selected with `PULUMI_CREDENTIAL_STORE` [#24212](https://github.com/pulumi/pulumi/pull/24212)
- [cli/new] Ask for a cloud provider and language in interactive `pulumi new` instead of listing every template [#24226](https://github.com/pulumi/pulumi/pull/24226)
- [sdk/go] Add `policyx.NewStackValidationPolicy` and wire up the analyzer's `AnalyzeStack` RPC so Go policy packs can validate the full stack [#24232](https://github.com/pulumi/pulumi/pull/24232)

### Bug Fixes

- [sdkgen/go] Generate valid Go package clauses for schema modules whose names contain hyphens [#24288](https://github.com/pulumi/pulumi/pull/24288)
- [sdkgen/nodejs] Export schema modules whose names contain hyphens under a valid sanitized identifier, including their type namespaces [#24288](https://github.com/pulumi/pulumi/pull/24288)
- [cli/import] `pulumi preview --import-file` no longer emits unknown values, and `pulumi import` rejects files that contain them [#24261](https://github.com/pulumi/pulumi/pull/24261)
- [auto/python] Add missing `program` argument on `preview_refresh` and `preview_destroy` stack methods [#24274](https://github.com/pulumi/pulumi/pull/24274)
- [cli/new] Fix cloning templates and repositories into paths containing symlinks with absolute targets [#24329](https://github.com/pulumi/pulumi/pull/24329)
- [cli/do] Fix global project lookup [#24334](https://github.com/pulumi/pulumi/pull/24334)

### Improvements

- [sdk/python] Use the resource monitor's advertised feature set consistently throughout the Python SDK [#24308](https://github.com/pulumi/pulumi/pull/24308)

### Miscellaneous

- [cli] Rewrite the `pulumi login` and `pulumi logout` help text to cover all supported state backends and document `PULUMI_ACCESS_TOKEN`, `--default-org`, and `--interactive` [#24319](https://github.com/pulumi/pulumi/pull/24319)
## 3.257.0 (2026-08-13)

### Features

- [cli] Offer to create a first project after logging in to an account with no stacks [#24133](https://github.com/pulumi/pulumi/pull/24133)
- [cli/do] Auto-assign identifiers to existing stack resources in `pulumi do` input expressions, and add `pulumi do show-resources` to list them [#24184](https://github.com/pulumi/pulumi/pull/24184)
- [cli/do] Make "`pulumi do <pkg> <resource> patch <name>` work in stateful mode, overlaying the supplied inputs onto the existing snippet" [#24295](https://github.com/pulumi/pulumi/pull/24295)
- [cli/state] Implement `pulumi state get` to show individual resources [#24191](https://github.com/pulumi/pulumi/pull/24191)
- [cli/do] Fall back to an auto-created project and stack under PULUMI_HOME when `pulumi do` is invoked outside of a Pulumi project [#24231](https://github.com/pulumi/pulumi/pull/24231)

### Bug Fixes

- [sdkgen/go] Generated output-form invokes pass their arguments to the core SDK without resolving them first, so invoke dependencies can be inferred from arguments; generated SDKs now require pulumi SDK v3.255.0 or later [#24060](https://github.com/pulumi/pulumi/pull/24060)
- [cli] Make '`pulumi stack history events --summary` report the program errors  from the language host [#24111](https://github.com/pulumi/pulumi/pull/24111)
- [cli/cloud] `pulumi api`: repeated `-H`/`--header` values for the same header name now all reach the wire, instead of each one silently overwriting the last [#24180](https://github.com/pulumi/pulumi/pull/24180)
- [cli/package] Maintain `--server` when adding to the packages section of Pulumi.yaml [#24189](https://github.com/pulumi/pulumi/pull/24189)
- [sdk/go] Fix panics in hooks to not crash the entire process [#24218](https://github.com/pulumi/pulumi/pull/24218)
- [programgen/go] `for` expressions are now generated as Go loops [#24228](https://github.com/pulumi/pulumi/pull/24228)
- [programgen/go] Fix invalid `_ := index` statement emitted for resources with a numeric `range` whose value variable is unused [#24227](https://github.com/pulumi/pulumi/pull/24227)
- [sdk/python] Report an error instead of hanging when a Python resource depends on its own parent [#24230](https://github.com/pulumi/pulumi/pull/24230)
- [sdkgen/go] Generate the missing Go input types for resource input properties that are deeply nested collections of object types [#24236](https://github.com/pulumi/pulumi/pull/24236)
- [programgen/go] Rename properties that collide with reserved names (e.g. `elementType`) the same way SDK codegen does, instead of emitting uncompilable code [#24235](https://github.com/pulumi/pulumi/pull/24235)
- [cli/display] Show the value being added when a refresh or provider diff reports an added property [#24245](https://github.com/pulumi/pulumi/pull/24245)
- [cli/plugin] Track when a plugin was last run so `pulumi plugin ls` reports an accurate last-used time on all platforms [#24251](https://github.com/pulumi/pulumi/pull/24251)
- [engine] Show secrets in diff display when `--show-secrets` is passed [#24253](https://github.com/pulumi/pulumi/pull/24253)
- [cli] Exit promptly when a command is cancelled while an HTTP request is being retried [#24276](https://github.com/pulumi/pulumi/pull/24276)

### Improvements

- [sdk/nodejs] Improve error message when resource registrations are still pending when pulumi exits [#24082](https://github.com/pulumi/pulumi/pull/24082)
- [cli] Pass the invoked command (e.g. `pulumi new`) to the browser-based login/signup flow so Pulumi Cloud can attribute signups to the command that triggered them [#24192](https://github.com/pulumi/pulumi/pull/24192)

### Miscellaneous

- [sdkgen] Extension-parameterized packages now namespace their resource and function tokens under their own package name rather than the base provider's [#24143](https://github.com/pulumi/pulumi/pull/24143)
- [java] Upgrade java to v1.35.0 [#24202](https://github.com/pulumi/pulumi/pull/24202)
- [backend/diy] The deprecation warning is now an error. PULUMI_DIY_BACKEND_IGNORE_DEPRECATION_WARNING is now PULUMI_DIY_BACKEND_IGNORE_DEPRECATION_ERROR. [#24216](https://github.com/pulumi/pulumi/pull/24216)
- [java] Upgrade java to v1.36.0 [#24243](https://github.com/pulumi/pulumi/pull/24243)
- [sdk/dotnet] Upgrade dotnet to v3.111.1 [#24249](https://github.com/pulumi/pulumi/pull/24249)
## 3.256.0 (2026-08-04)

### Features

- [cli] Add `--ignore-protect` flag to `pulumi up`, `pulumi preview` and `pulumi destroy` to allow deleting protected resources without unprotecting them in the state first [#24053](https://github.com/pulumi/pulumi/pull/24053)
- [cli/env] Add an optional `--export-env-vars` flag to the `env provider {aws,azure,gcp}-login` commands to also set the standard SDK environment variables referencing the login outputs [#24055](https://github.com/pulumi/pulumi/pull/24055)
- [cli] Add a `--server` flag to `pulumi package add`, `publish`, `get-schema`, `get-mapping`, `gen-sdk`, `info` and `pulumi schema check` that skips package resolution and uses the given URL as the plugin download URL [#24107](https://github.com/pulumi/pulumi/pull/24107)

### Bug Fixes

- [backend/service] Fix `pulumi login --insecure` not being reflected in the stack's service secrets manager state, which caused TLS verification failures against self-hosted backends using self-signed certificates [#24134](https://github.com/pulumi/pulumi/pull/24134)
- [cli] Scope current stack selection to the active backend so switching backends no longer surfaces stale stack errors [#23974](https://github.com/pulumi/pulumi/pull/23974)
- [programgen/go] Parent an invoke written inside a component to that component, lower a component's outputs, and only import `fmt` when a component needs it [#24019](https://github.com/pulumi/pulumi/pull/24019)
- [programgen/python] Parent an invoke written inside a component to that component, so it resolves the component's providers [#24018](https://github.com/pulumi/pulumi/pull/24018)
- [sdk/nodejs] Defer output-form invokes that depend on a remote component whose resources are pending creation, by declaring invoke dependencies to the engine [#24042](https://github.com/pulumi/pulumi/pull/24042)
- [engine] Gate invokes on the created-ness of their declared dependencies, including the children of remote components, resolving them as unknown during previews that still have to create them [#24040](https://github.com/pulumi/pulumi/pull/24040)
- [sdk/go] Defer output-form invokes that depend on a remote component whose resources are pending creation, by declaring invoke dependencies to the engine [#24044](https://github.com/pulumi/pulumi/pull/24044)
- [pcl] Declare invoke dependencies to the engine so invokes that depend on pending resources, including remote components, resolve as unknown during previews [#24041](https://github.com/pulumi/pulumi/pull/24041)
- [sdk/python] Defer output-form invokes that depend on a remote component whose resources are pending creation, by declaring invoke dependencies to the engine [#24043](https://github.com/pulumi/pulumi/pull/24043)
- [cli/env] `env provider` no longer writes a new environment revision when the resulting definition is unchanged [#24055](https://github.com/pulumi/pulumi/pull/24055)
- [sdk/go] Output-form invokes now infer their resource dependencies from their arguments, so they are skipped during preview while a dependent resource is pending creation and their results carry those dependencies [#24054](https://github.com/pulumi/pulumi/pull/24054)
- [sdkgen/go] Fixes nested optional output conversions [#24096](https://github.com/pulumi/pulumi/pull/24096)
- [engine] Fix a plugin process leak in `NewPolicyAnalyzer` when `ConfigureStack` fails after the plugin has booted [#24106](https://github.com/pulumi/pulumi/pull/24106)
- [programgen/go] Avoid redundant applies when projecting properties from generated Go object outputs [#24112](https://github.com/pulumi/pulumi/pull/24112)
- [backend/diy] Fix 403 errors writing to third-party S3-compatible backends (e.g. IBM COS, MinIO) by defaulting request_checksum_calculation to when_required when the s3:// backend URL sets a custom endpoint [#24109](https://github.com/pulumi/pulumi/pull/24109)
- [programgen/nodejs] Avoid redundant applies when projecting properties from Node.js outputs [#24119](https://github.com/pulumi/pulumi/pull/24119)
- [programgen/python] Avoid redundant applies when projecting properties from Python outputs [#24120](https://github.com/pulumi/pulumi/pull/24120)
- [sdk] Fix apply erroring for skipped resources [#24108](https://github.com/pulumi/pulumi/pull/24108)
- [cli] Retry rate-limited (HTTP 429) API requests when they are safe to retry, honoring the server's Retry-After header [#24131](https://github.com/pulumi/pulumi/pull/24131)
- [cli] Exit non-zero from remote operations (`pulumi up --remote`, `pulumi deployment run`) when the deployment fails [#24155](https://github.com/pulumi/pulumi/pull/24155)
- [cli/new] Resolve and install packages required by the program during `pulumi new`, as `pulumi install` does [#24126](https://github.com/pulumi/pulumi/pull/24126)
- [cli] Make --remote not require a Pulumi.yaml file to be present [#24128](https://github.com/pulumi/pulumi/pull/24128)
- [cli/import] Generate explicit providers in the import file `resources` [#24135](https://github.com/pulumi/pulumi/pull/24135)
- [sdk/nodejs] Fix trustedDependencies parsing for bun [#24145](https://github.com/pulumi/pulumi/pull/24145)
- [auto/go] ImportResources no longer leaks `--stack` into the converter's arguments when converter args are passed [#24146](https://github.com/pulumi/pulumi/pull/24146)
- [auto/go] Fix `ImportResources` when `GenerateCode(false)` is set [#24147](https://github.com/pulumi/pulumi/pull/24147)
- [sdk/go] Fix hooks and transforms causing panics with mocks [#24161](https://github.com/pulumi/pulumi/pull/24161)
- [programgen/go] Fix plain invokes emitting nonexistent `...ArgsArgs` argument types [#24172](https://github.com/pulumi/pulumi/pull/24172)

### Improvements

- [cli/import] Error when running `pulumi import --from terraform` in a Pulumi HCL project [#23744](https://github.com/pulumi/pulumi/pull/23744)
- [programgen] Add `ID` type to PCL [#22702](https://github.com/pulumi/pulumi/pull/22702)
- [engine] Give the resource monitor's `Invoke` its own response message, separating it from the one a provider returns [#24100](https://github.com/pulumi/pulumi/pull/24100)
- [cli/do] Allow stateful resources to register their own provider resources based on provider inputs on the command line [#24098](https://github.com/pulumi/pulumi/pull/24098)
- [cli] Refresh the first-login welcome message to link your Pulumi Cloud console and the Pulumi changelog [#24122](https://github.com/pulumi/pulumi/pull/24122)
- [cli/do] Add support for the `--provider` argument for stateful operations [#24132](https://github.com/pulumi/pulumi/pull/24132)
- [programgen/go] Better typing for maps, using known types rather than `map[string]interface{}` [#24142](https://github.com/pulumi/pulumi/pull/24142)
- [cli/import] Serve the package-resolver service to state converters via `resolver_target` on `ConvertStateRequest`, so converters can resolve package specifications the same way the CLI does [#24174](https://github.com/pulumi/pulumi/pull/24174)

### Miscellaneous

- [cli] Retire the Pulumi AI mode of `pulumi new` (interactive choice and `--ai`/`--language` flags). The backing service has been shut down; use `pulumi neo` instead. [#24116](https://github.com/pulumi/pulumi/pull/24116)
- [sdk/dotnet] Upgrade dotnet to v3.110.0 [#24175](https://github.com/pulumi/pulumi/pull/24175)
- [yaml] Upgrade yaml to v1.38.1 [#24175](https://github.com/pulumi/pulumi/pull/24175)
## 3.255.0 (2026-07-28)

### Features

- [cli] Add an `--extension` flag to package commands for extension-parameterized packages, reinstalled from `Pulumi.yaml` on `pulumi install`
- [cli] Project files to disk and surface their paths as environment variables for all output formats when opening an ESC environment [#23993](https://github.com/pulumi/pulumi/pull/23993)
- [engine] Resolve an invoke's provider from the `providers` option of the parent named on the request, matching the resolution applied to resource registrations [#24016](https://github.com/pulumi/pulumi/pull/24016)
- [cli/do] Add `--resources` to refer to existing resources in state in `do` input expressions [#24037](https://github.com/pulumi/pulumi/pull/24037)

### Bug Fixes

- [programgen/nodejs] Parent an invoke written inside a component to that component, so it resolves the component's providers [#24017](https://github.com/pulumi/pulumi/pull/24017)
- [pcl] Apply the `providers` option of a `component` block to the resources and invokes it declares [#24016](https://github.com/pulumi/pulumi/pull/24016)
- [cli/import] Fix import file generation when parent resources share names [#24069](https://github.com/pulumi/pulumi/pull/24069)
- [cli] Fix parallel `pulumi install` processes sharing a `PULUMI_HOME` intermittently failing with a missing provider executable error [#24080](https://github.com/pulumi/pulumi/pull/24080)
- [sdk/python] Allow Construct and Call methods to run concurrently in provider servers [#24081](https://github.com/pulumi/pulumi/pull/24081)

### Improvements

- [engine] Support strings containing non-UTF8 bytes flowing between providers, the engine, state, and languages that opt in (Go and PCL initially) [#23856](https://github.com/pulumi/pulumi/pull/23856)
- [cli] Add a `--summary` flag to `pulumi stack history events` that reduces a past update's events to the same summary shape as a live `pulumi up --output json`, extended with error diagnostics and failed-resource markers [#23960](https://github.com/pulumi/pulumi/pull/23960)
- [protobuf] Allow state converters to supply resource inputs and outputs in ConvertState responses [#23987](https://github.com/pulumi/pulumi/pull/23987)
- [engine] Allow policy packs to point to executable binaries, not just script folders [#24052](https://github.com/pulumi/pulumi/pull/24052)
- [cli/display] The Neo diagnostics link now suggests `pulumi neo --debug-update` or `pulumi neo --debug-preview` to investigate the failed operation [#24075](https://github.com/pulumi/pulumi/pull/24075)
- [sdk/python] Allow `UV_PROJECT_ENVIRONMENT` to override the virtualenv path if uv is used [#24077](https://github.com/pulumi/pulumi/pull/24077)
- [cli] Allow otel traces to be sent over https [#24078](https://github.com/pulumi/pulumi/pull/24078)
## 3.254.0 (2026-07-23)

### Features

- [cli] Add `pulumi logs share` command for sharing logs with Pulumi [#22546](https://github.com/pulumi/pulumi/pull/22546)
- [cli] Add `pulumi stack migrate` to migrate a stack from another backend to the currently logged-in backend, including re-encrypting config secrets and stack state under the target secrets provider [#22902](https://github.com/pulumi/pulumi/pull/22902)
- [cli/config] Add an `--override-env` flag to `up`, `preview`, `destroy`, and `refresh` to substitute imported environments for a single run without editing the stack config [#23562](https://github.com/pulumi/pulumi/pull/23562)
- [cli] Add `pulumi neo acp` to run Neo as an Agent Client Protocol agent over stdio for ACP-capable editors, with read-only and plan mode exposed as session config options [#23886](https://github.com/pulumi/pulumi/pull/23886)
- [cli/neo] Retry transient `pulumi neo` stream and message-send failures, and add `pulumi neo resume` with chat history [#23835](https://github.com/pulumi/pulumi/pull/23835)
- [cli/neo] Make Ctrl+C clear typed text and preserve Ctrl+A/Ctrl+E line navigation in `pulumi neo` [#23932](https://github.com/pulumi/pulumi/pull/23932)
- [cli/do] Add `upsert` to do, allowing resources to be statefully created or updated in a stack [#23813](https://github.com/pulumi/pulumi/pull/23813)
- [sdk/python] Add `pulumi.run` for natively awaited Python program entrypoints that can return stack outputs [#23945](https://github.com/pulumi/pulumi/pull/23945)
- [cli/do] Allow expressions for number inputs [#23954](https://github.com/pulumi/pulumi/pull/23954)
- [cli/do] Allow expressions for boolean inputs [#23967](https://github.com/pulumi/pulumi/pull/23967)
- [cli/policy] Add `--runtime-options` to `pulumi policy new` [#23992](https://github.com/pulumi/pulumi/pull/23992)
- [cli/do] Add support for stateful create [#23996](https://github.com/pulumi/pulumi/pull/23996)
- [cli/do] Add support for stateful delete [#24000](https://github.com/pulumi/pulumi/pull/24000)

### Bug Fixes

- [sdkgen/go] Fix Go codegen for plain properties nested inside non-plain objects [#22524](https://github.com/pulumi/pulumi/pull/22524)
- [cli/neo] Keep `pulumi neo` connected during quiet periods when the event stream only receives keep-alive heartbeats [#23935](https://github.com/pulumi/pulumi/pull/23935)
- [engine] Validate snippets before persisting them [#23920](https://github.com/pulumi/pulumi/pull/23920)
- [backend] Fix dangling ReplaceWith references in the journal replayer [#23927](https://github.com/pulumi/pulumi/pull/23927)
- [cli/do] Fix the converter plugin not being called if just attributes needed converting [#23948](https://github.com/pulumi/pulumi/pull/23948)
- [programgen/go] Generate compilable Go for programs that use discriminated union members as array/list elements [#23980](https://github.com/pulumi/pulumi/pull/23980)

### Improvements

- [cli] Align commands with the CLI naming guidelines, adding `ls`, `rm`, `delete`, `mv`, `update`, `modify`, `create` and `setup` aliases to list/remove/move/edit/new commands and making `state remove` and `package remove` the canonical names with `delete` kept as an alias [#23903](https://github.com/pulumi/pulumi/pull/23903)
- [cli] Suggest closely-matching commands from the whole command tree when an unknown command is entered [#23848](https://github.com/pulumi/pulumi/pull/23848)
- [cli] Print help but exit with a non-zero code when `pulumi` is run without a command, matching the behavior of other group commands [#23848](https://github.com/pulumi/pulumi/pull/23848)
- [programgen] Support `onError` resource hooks in generated Go, NodeJS, and Python programs and in the PCL runtime, retrying the failed operation when the hook command exits successfully [#23839](https://github.com/pulumi/pulumi/pull/23839)
- [protobuf] Add parent and properties fields to ResourceImport so state converters can express resource hierarchy and property filters [#23929](https://github.com/pulumi/pulumi/pull/23929)
- [protobuf] Allow state converters to declare explicit providers as resources in ConvertState responses and attach imported resources to them via the new provider field [#23975](https://github.com/pulumi/pulumi/pull/23975)
- [cli] Redact secrets in property values in logs [#23931](https://github.com/pulumi/pulumi/pull/23931)
- [cli] Make `-v<n> --logflow` no longer produce separate log files for plugins [#23938](https://github.com/pulumi/pulumi/pull/23938)
- [protobuf] Pass a schema loader target to state converters in ConvertStateRequest [#23944](https://github.com/pulumi/pulumi/pull/23944)
- [cli/import] Allow explicit providers to be declared in the resources section of an import file and referenced by name [#23972](https://github.com/pulumi/pulumi/pull/23972)
- [cli] Remove the template count from `pulumi new --help`, which required a slow template listing before help could display [#23973](https://github.com/pulumi/pulumi/pull/23973)
- [cli/import] Support inputs and outputs on resources in import files, importing supplied state directly and skipping the provider read when outputs are given [#23984](https://github.com/pulumi/pulumi/pull/23984)

### Miscellaneous

- [sdk] Move RetrieveGitFolder to the gitutil package [#23955](https://github.com/pulumi/pulumi/pull/23955)
- [sdk] Move template helpers from workspace to pkg/cmd/pulumi/templates [#23963](https://github.com/pulumi/pulumi/pull/23963)
## 3.253.0 (2026-07-14)

### Features

- [auto/go] Support --import-pending-creates for refresh command in Go Automation API for preview refresh and refresh operations [#23833](https://github.com/pulumi/pulumi/pull/23833)

### Bug Fixes

- [sdk] Precompose filenames to NFC on macOS when matching ignore patterns during archive creation, mirroring git's core.precomposeunicode so composed patterns match decomposed filenames [#23566](https://github.com/pulumi/pulumi/pull/23566)
- [cli] Respect the -v log level again so that without -v only warnings and errors are written to stderr [#23910](https://github.com/pulumi/pulumi/pull/23910)
- [codegen] Correctly generate provider resources declared inside PCL components for Node.js, Python and Go [#23904](https://github.com/pulumi/pulumi/pull/23904)

### Improvements

- [cli] Add a `--version` flag to the `pulumi` command that prints the version, same as `pulumi version` [#23898](https://github.com/pulumi/pulumi/pull/23898)
- [cli] Align `env` commands with the CLI naming guidelines, making `list`, `remove` and `move` the canonical names with `ls`, `rm`, `delete` and `mv` kept as aliases [#23901](https://github.com/pulumi/pulumi/pull/23901)
## 3.252.0 (2026-07-13)

### Features

- [auto] Add `import` to the generated automation APIs for NodeJS, Python and Go [#23876](https://github.com/pulumi/pulumi/pull/23876)

### Bug Fixes

- [cli] Exit with a non-zero code when a command group such as `pulumi env` is given an unknown subcommand or no subcommand at all [#23814](https://github.com/pulumi/pulumi/pull/23814)
- [cli] Fix a panic when displaying a stack-level policy violation [#23692](https://github.com/pulumi/pulumi/pull/23692)
- [cli] Make reading non-secret stack outputs and running `pulumi about` no longer require the passphrase for passphrase-encrypted stacks [#23820](https://github.com/pulumi/pulumi/pull/23820)
- [cli] Avoid `pulumi logs <command>` showing the log for the currently running command [#23887](https://github.com/pulumi/pulumi/pull/23887)

### Improvements

- [cli] Improve the error message when using Pulumi ESC with a DIY backend to suggest logging into Pulumi Cloud [#23811](https://github.com/pulumi/pulumi/pull/23811)
- [cli] Show command name for cli commands when running any command that lists logs [#23889](https://github.com/pulumi/pulumi/pull/23889)
- [cli/display] Render strings containing non-UTF8 bytes as b"<base64>" in diffs and JSON output [#23870](https://github.com/pulumi/pulumi/pull/23870)

### Bug Fixes

- [cli/do] Fix calling delete on PF resources that need read called first [#23837](https://github.com/pulumi/pulumi/pull/23837)
- [cli/env] Submit the change request created by `pulumi env open-request` so it is pending approval instead of being left as an unsubmitted draft [#23802](https://github.com/pulumi/pulumi/pull/23802)

### Improvements

- [cli/env] Add a `--reason` flag to `pulumi env open-request` to explain the request to approvers [#23802](https://github.com/pulumi/pulumi/pull/23802)

### Bug Fixes

- [cli/neo] Fix the initial prompt sometimes rendering above the welcome banner in `pulumi neo` [#23831](https://github.com/pulumi/pulumi/pull/23831)

### Improvements

- [cli/state] Improve the error message when a resource URN is not found in the state for `pulumi state` commands, suggesting close-matching URNs and how to list the URNs in the stack [#23812](https://github.com/pulumi/pulumi/pull/23812)

### Bug Fixes

- [engine] Fix importing a resource whose import identifier differs from its canonical ID causes the resource to be deleted on a subsequent update [#23834](https://github.com/pulumi/pulumi/pull/23834)

### Improvements

- [pcl] Allow binding hooks to a resource's `onError` option [#23838](https://github.com/pulumi/pulumi/pull/23838)

### Bug Fixes

- [programgen] Deduplicate identical apply arguments to avoid unnecessary Promise.all/pulumi.all/Output.All in generated code [#22293](https://github.com/pulumi/pulumi/pull/22293)
- [sdk] Failed resource registrations will return faulted outputs, not unknown outputs [#23844](https://github.com/pulumi/pulumi/pull/23844)

### Features

- [sdk/nodejs] Add a `production` runtime option for Node.js projects. When set to `true` in `Pulumi.yaml`, `pulumi install` skips `devDependencies` (npm `--production`, pnpm `--production`, yarn `--production`). [#23849](https://github.com/pulumi/pulumi/pull/23849)

### Bug Fixes

- [sdk/nodejs] Fix empty node_modules folders in serialized function archives when using pnpm or symlinked workspace packages [#23866](https://github.com/pulumi/pulumi/pull/23866)

### Miscellaneous

- [sdk/nodejs] Report the TypeScript version in `pulumi about` [#23850](https://github.com/pulumi/pulumi/pull/23850)
- [sdk/nodejs] Update OpenTelemetry dependencies [#23855](https://github.com/pulumi/pulumi/pull/23855)
## 3.251.0 (2026-07-08)

### Bug Fixes

- [cli] Show a `retain` marker for retain-on-delete resources in `--diff` output [#23754](https://github.com/pulumi/pulumi/pull/23754)
- [cli] Don't miscopy out archives [#23798](https://github.com/pulumi/pulumi/pull/23798)

### Miscellaneous

- [cli] Add `pulumi neo --debug-update` and `pulumi neo --debug-preview` flags to investigate a failed update or preview, suggested in the failure output [#23499](https://github.com/pulumi/pulumi/pull/23499)

### Improvements

- [cli/convert] Add an `ecosystem` field to converter mapping requests so a converter can request mappings for the ecosystem it consumes rather than its own name [#23804](https://github.com/pulumi/pulumi/pull/23804)
- [cli/deployment] `pulumi deployment settings` no longer writes the local `Pulumi.<stack>.deploy.yaml` file: the experimental `init`, `pull`, `configure`, and `env` subcommands have been removed, and the CLI no longer calls the deployment-settings encrypt endpoint. `get`/`edit`/`destroy` continue to manage settings directly in Pulumi Cloud [#23480](https://github.com/pulumi/pulumi/pull/23480)
- [cli/deployment] The deployment settings file (`Pulumi.<stack>.deploy.yaml`) has been removed entirely. The experimental `pulumi deployment settings push` (`update`/`up`) command, the `--config-file` flag, and the SDK helpers that read the file have been removed. Manage deployment settings directly in Pulumi Cloud with `pulumi deployment settings get`, `edit`, and `destroy` [#23480](https://github.com/pulumi/pulumi/pull/23480)

### Bug Fixes

- [cli/display] Prevent plugin debug logs from appearing as raw JSON in the CLI's output when logging with `--logtostderr` [#23633](https://github.com/pulumi/pulumi/pull/23633)

### Improvements

- [cli/env] Report the new revision number when an environment definition is updated (e.g. `pulumi env edit`, `pulumi env provider`, `pulumi env version rollback`) [#23799](https://github.com/pulumi/pulumi/pull/23799)

### Miscellaneous

- [cli/env] Fold the Pulumi ESC engine and CLI into the pulumi/pulumi monorepo, removing the sdk↔esc Go module cycle. Internal refactor with no user-facing behavior change; `pulumi env`/`pulumi esc` are unaffected. [#23746](https://github.com/pulumi/pulumi/pull/23746)

### Improvements

- [cli/import] Support importing resources under parameterized providers from a converter or import file [#23763](https://github.com/pulumi/pulumi/pull/23763)
- [cli/import] Support importing resources under extension-parameterized providers [#23779](https://github.com/pulumi/pulumi/pull/23779)

### Features

- [engine] Add `TargetSnippets` to deployment options to target snippets by UUID. [#23745](https://github.com/pulumi/pulumi/pull/23745)

### Improvements

- [engine] Add OpenTelemetry spans to the StackReference read path so performance traces can pinpoint slow snapshot fetches, deserialization, or secret decryption [#23787](https://github.com/pulumi/pulumi/pull/23787)

### Features

- [programgen/pcl] Invoke functions declared with multi-argument inputs using positional arguments in PCL [#23571](https://github.com/pulumi/pulumi/pull/23571)

### Bug Fixes

- [sdk/nodejs] Don't include the version in module paths when serializing functions when using pnpm [#23767](https://github.com/pulumi/pulumi/pull/23767)
- [sdk/nodejs] Support pnpm 11 [#23815](https://github.com/pulumi/pulumi/pull/23815)

### Features

- [sdkgen] Generate SDKs and programs for extension-parameterized packages [#23579](https://github.com/pulumi/pulumi/pull/23579)
## 3.250.0 (2026-07-02)

### Bug Fixes

- [cli/engine] Fix recursive property log marshaling [#23773](https://github.com/pulumi/pulumi/pull/23773)
## 3.249.0 (2026-07-01)

### Bug Fixes

- [backend/diy] Fix `pulumi stack tag rm` not removing the last tag on self-managed (diy) backends [#23702](https://github.com/pulumi/pulumi/pull/23702)
- [backend/service] Don't fail a operation due to a logging failure [#23704](https://github.com/pulumi/pulumi/pull/23704)

### Features

- [cli] Add `--skip-config-validation` flag to preview, up, refresh, and destroy to skip validation of stack config against the project config schema [#23691](https://github.com/pulumi/pulumi/pull/23691)
- [cli] Enable automatic logging for every command by default [#23731](https://github.com/pulumi/pulumi/pull/23731)

### Bug Fixes

- [cli] Don't ignore diffs in `Output` values [#23703](https://github.com/pulumi/pulumi/pull/23703)
- [cli] Use display resource type names in policy violation output [#23705](https://github.com/pulumi/pulumi/pull/23705)

### Improvements

- [cli] Add `--output $format` flag to `pulumi stack {list,history,tag list}` [#23686](https://github.com/pulumi/pulumi/pull/23686)
- [cli] Add --output $format to `pulumi policy list` and `pulumi policy group list` [#23698](https://github.com/pulumi/pulumi/pull/23698)
- [cli] Add --output $format to `pulumi project list` [#23699](https://github.com/pulumi/pulumi/pull/23699)
- [cli] Add `--output $format` flag to `pulumi config env list` [#23706](https://github.com/pulumi/pulumi/pull/23706)
- [cli] `pulumi login` will warn if the given login differs from PULUMI_BACKEND_URL [#23716](https://github.com/pulumi/pulumi/pull/23716)
- [cli/convert] Error when converting a Terraform program to the `hcl` language [#23742](https://github.com/pulumi/pulumi/pull/23742)
- [cli/engine] Fix TestDebuggerAttach for dlv@1.27 [#23693](https://github.com/pulumi/pulumi/pull/23693)
- [cli/plugin] Add `--output $format` to `pulumi plugin list` [#23688](https://github.com/pulumi/pulumi/pull/23688)

### Features

- [cli/policy] Add a `--file` flag to `pulumi policy analyze` to analyze a state file (as produced by `pulumi stack export`) without requiring a stack or backend login [#23664](https://github.com/pulumi/pulumi/pull/23664)

### Miscellaneous

- [pkg/testing] Allow ProgramTest to use npm for Node.js tests [#23675](https://github.com/pulumi/pulumi/pull/23675)

### Bug Fixes

- [programgen] Generate numeric `range` loops in NodeJS with a per-iteration binding so deferred applies in the loop body observe the correct index

### Improvements

- [sdk] Update the dotnet and java language runtimes [#23755](https://github.com/pulumi/pulumi/pull/23755)

### Bug Fixes

- [sdk/go] Fix FileArchive nested in an AssetArchive producing zip/tar entries with backslashes on Windows [#23750](https://github.com/pulumi/pulumi/pull/23750)

### Improvements

- [sdk/go] Move provider RPC setup code to the sdk module [#23695](https://github.com/pulumi/pulumi/pull/23695)
- [sdk/nodejs] Use npm as the package manager for the Node.js SDK [#23655](https://github.com/pulumi/pulumi/pull/23655)
- [sdk/nodejs] Remove the `fdir` and `picomatch` dependencies; the Node.js SDK now requires Node.js 22 or later [#23722](https://github.com/pulumi/pulumi/pull/23722)

### Bug Fixes

- [sdk/python] Fix `deletedWith` and `replaceWith` resource options in Python component resource providers [#23710](https://github.com/pulumi/pulumi/pull/23710)
- [sdkgen/python] Cache package references per-deployment in generated SDKs [#22459](https://github.com/pulumi/pulumi/pull/22459)
## 3.248.0 (2026-06-24)

### Bug Fixes

- [cli] Fix a panic in `pulumi package get-schema` when binding a schema that references an uninstalled plugin [#23647](https://github.com/pulumi/pulumi/pull/23647)

### Improvements

- [cli] Add options to `pulumi stack get` for parity with bare `pulumi stack` [#23623](https://github.com/pulumi/pulumi/pull/23623)
- [cli] Add `--output` flag to about and whoami commands [#23651](https://github.com/pulumi/pulumi/pull/23651)

### Features

- [engine] Add support for 'snippets', blocks of PCL kept in state to track ad-hoc resources [#23286](https://github.com/pulumi/pulumi/pull/23286)
- [engine] Send the address of a schema loader service to resource providers as part of the provider handshake [#23645](https://github.com/pulumi/pulumi/pull/23645)
- [engine] Send the address of a package resolver service to resource providers as part of the provider handshake [#23654](https://github.com/pulumi/pulumi/pull/23654)

### Bug Fixes

- [programgen] Guard references to conditionally-created (boolean `range`) resources in generated Python and NodeJS programs so they type-check [#23634](https://github.com/pulumi/pulumi/pull/23634)
- [programgen] Generate map `range` resource collections as key-indexed maps in Python and NodeJS so they can be indexed by key [#23639](https://github.com/pulumi/pulumi/pull/23639)

### Features

- [sdk/nodejs] Add `Output.recover` to catch and recover from exceptions in outputs [#23642](https://github.com/pulumi/pulumi/pull/23642)

### Bug Fixes

- [sdkgen] Fix extra trailing new lines in comments [#23619](https://github.com/pulumi/pulumi/pull/23619)

### Improvements

- [sdkgen] Require callers to pass an explicit schema loader when binding PCL programs and package schemas [#23672](https://github.com/pulumi/pulumi/pull/23672)
## 3.247.0 (2026-06-18)

### Bug Fixes

- [cli] Ensure `pulumi logout` clears the current tokenless backend in coding agent environments [#23540](https://github.com/pulumi/pulumi/pull/23540)
- [cli] Read Git metadata correctly in repositories that enable the worktreeConfig extension, such as those hosted on Azure DevOps [#23535](https://github.com/pulumi/pulumi/pull/23535)

### Improvements

- [cli] Respect PULUMI_SKIP_CONFIRMATIONS whenever we ask for confirmation [#23607](https://github.com/pulumi/pulumi/pull/23607)
- [cli] Use list and remove as the canonical names for list/remove commands, with ls and rm as aliases [#23608](https://github.com/pulumi/pulumi/pull/23608)

### Features

- [cli/config] Add --raw flag to `pulumi config set` to avoid stripping newlines when input is piped through stdin [#23593](https://github.com/pulumi/pulumi/pull/23593)

### Bug Fixes

- [cli/display] Show interrupted steps as interrupted instead of as finished [#23510](https://github.com/pulumi/pulumi/pull/23510)

### Features

- [cli/do] Add `--provider` flag to pull provider config to use from existing provider state [#23560](https://github.com/pulumi/pulumi/pull/23560)
- [cli/engine] Resource providers now receive the active login's API address and access token through PULUMI_API and PULUMI_ACCESS_TOKEN [#23589](https://github.com/pulumi/pulumi/pull/23589)
- [cli/neo] Add a `--disable-integrations` flag to `pulumi neo` that runs the task with no integration credentials [#23531](https://github.com/pulumi/pulumi/pull/23531)

### Bug Fixes

- [cli/plugin] Allow plugin tarballs containing symlinks [#23587](https://github.com/pulumi/pulumi/pull/23587)

### Miscellaneous

- [cli/plugin] Document the `pulumi plugin run` command by including it in the generated CLI docs [#23559](https://github.com/pulumi/pulumi/pull/23559)

### Improvements

- [docs] Generate redirects for command aliases [#23610](https://github.com/pulumi/pulumi/pull/23610)

### Features

- [engine] Send the address of a mapper service to resource providers as part of the provider handshake

### Improvements

- [engine] Serve raw schema bytes from the engine's schema loader service instead of binding and re-marshaling the full schema on every request [#23551](https://github.com/pulumi/pulumi/pull/23551)

### Features

- [programgen/go] Support functions with multiArgumentInputs [#23554](https://github.com/pulumi/pulumi/pull/23554)
- [programgen/python] Support functions with multiArgumentInputs [#23574](https://github.com/pulumi/pulumi/pull/23574)

### Improvements

- [sdk/go] The `plugin.Host` interface is now stateless with respect to workspaces; host methods that boot or resolve plugins take a `plugin.Context` carrying the workspace state, and closing a `plugin.Context` no longer closes a host that was passed in to its constructor [#23508](https://github.com/pulumi/pulumi/pull/23508)

### Features

- [sdk/nodejs] Registered resources can now be retrieved from the mock monitor for test assertions [#20539](https://github.com/pulumi/pulumi/pull/20539)

### Bug Fixes

- [sdk/nodejs] Fix `pulumi package add` failing with pnpm when the generated SDK has a scoped package name (`@`-prefix), caused by pnpm's `pkg set` rejecting `@` in dot-notation property paths [#23365](https://github.com/pulumi/pulumi/pull/23365)

### Improvements

- [sdk/nodejs] Allow running the postinstall script for local SDKs under npm 12 [#23568](https://github.com/pulumi/pulumi/pull/23568)

### Features

- [sdk/python] Add `Output.recover` to catch and recover from exceptions in outputs [#23591](https://github.com/pulumi/pulumi/pull/23591)

### Improvements

- [sdk/python] Add register_package helper to cache package references per deployment [#22459](https://github.com/pulumi/pulumi/pull/22459)

### Features

- [sdkgen] Adds support for language agnostic cross references in schemas. Use the form `{{% ref <target> %}}` to reference other schema components in markdown descriptions. Such as `{{% ref [#21369](https://github.com/pulumi/pulumi/pull/21369)
- [sdkgen] Add extension parameterization to the package schema model [#23536](https://github.com/pulumi/pulumi/pull/23536)

### Miscellaneous

- [sdkgen] Modules can no longer be nested under the index module, this was never well supported and is now a strict bind error [#23436](https://github.com/pulumi/pulumi/pull/23436)

### Features

- [sdkgen/go] Support functions with multiArgumentInputs [#23554](https://github.com/pulumi/pulumi/pull/23554)
- [sdkgen/python] Support functions with multiArgumentInputs [#23574](https://github.com/pulumi/pulumi/pull/23574)
- [cli/auth] When `credentials.json` carries an OAuth refresh token, the CLI now auto-refreshes the access token on 401 and retries the request once, instead of returning a "login required" error [#23430](https://github.com/pulumi/pulumi/pull/23430)

### Bug Fixes

- [codegen/pcl] Fix version comparison in NeedsVersionResourceOption to use semver.Version.Equals and reject "v"-prefixed versions [#https://github.com/pulumi/pulumi/pull/23441](https://github.com/pulumi/pulumi/pull/https://github.com/pulumi/pulumi/pull/23441)
## 3.246.0 (2026-06-11)

### Features

- [cli] Add `pulumi logs ls` to list automatic log files [#23449](https://github.com/pulumi/pulumi/pull/23449)
- [cli] Add `pulumi logs rm` to remove automatic log files
- [cli] Include the list of affected resources (urn, type, name, op, parent) in `--output json` for `preview`, `up`, `destroy`, and `refresh`
- [cli] Support Pulumi projects without a runtime across CLI operations and Automation API project settings [#23489](https://github.com/pulumi/pulumi/pull/23489)
- [cli/do] Add a `--stateless` flag to `pulumi do`. `create`, `patch`, and `delete` now require `--stateless` for the existing direct-provider behavior; the default will switch to a stateful (engine-driven) implementation in a future release
- [cli/env] Support ephemeral agent auth instructions for ESC API unauthorized errors in detected agent sessions [#23402](https://github.com/pulumi/pulumi/pull/23402)
- [sdk] Add a `read` field to `customTimeouts` so users can configure a timeout for resource read operations [#23459](https://github.com/pulumi/pulumi/pull/23459)

### Bug Fixes

- [backend/diy] Fix backwards incompatible gocloud.dev changes [#23525](https://github.com/pulumi/pulumi/pull/23525)
- [cli/neo] The `pulumi neo` TUI now adapts its colors to the terminal background instead of hardcoding a dark scheme [#23333](https://github.com/pulumi/pulumi/pull/23333)
- [cli/neo] Increase the `pulumi neo` task-creation timeout so backend cold starts no longer fail [#23444](https://github.com/pulumi/pulumi/pull/23444)
- [cli/neo] Ensure pulumi neo resolves the same Pulumi access token as pulumi preview when running in-process preview and up operations [#23452](https://github.com/pulumi/pulumi/pull/23452)
- [pcl] Recursively fill schema-declared output fields on resources, so PCL programs that traverse into an optional inner field of a nested output object no longer fail at runtime with an "unsupported attribute" error [#23458](https://github.com/pulumi/pulumi/pull/23458)
- [pcl] Resolve config variables whose default value is derived from an invoke to the invoke's result instead of an unknown value [#23494](https://github.com/pulumi/pulumi/pull/23494)
- [programgen/go] double-wrapping of plain values passed to input types when generating Go programs [#23418](https://github.com/pulumi/pulumi/pull/23418)
- [programgen/go] Fix Go program generation to no longer produce `**T` when an output traversal lands on an optional struct field, and to emit the correct `pulumi.<T>ArrayOutput` cast for traversals to slice-typed fields [#23458](https://github.com/pulumi/pulumi/pull/23458)
- [sdk] Reject tar entries with path traversal components when extracting archives [#23485](https://github.com/pulumi/pulumi/pull/23485)
- [sdk/go] Applying a transformation to a resource no longer drops the resource's parent in the `RegisterResource` call [#14826](https://github.com/pulumi/pulumi/pull/14826)
- [sdk/nodejs] Fix local SDKs added with `pulumi package add` not being built when using pnpm 10.34.2 or newer
- [sdkgen] Validate schema names to not contain whitespace or control characters [#23460](https://github.com/pulumi/pulumi/pull/23460)
- [cli/auth] BREAKING: Delete all backend config when logging out [#23358](https://github.com/pulumi/pulumi/pull/23358)

### Improvements

- [cli] Support Ctrl+Z to suspend a running `pulumi neo` session and restore the transcript on resume with `fg` [#https://github.com/pulumi/pulumi/issues/23394](https://github.com/pulumi/pulumi/pull/https://github.com/pulumi/pulumi/issues/23394)
- [cli] Remove the experimental `pulumi ai web` command [#23517](https://github.com/pulumi/pulumi/pull/23517)
- [cli/cloud] Improve the interactive `pulumi login` prompt wording and coloring [#23417](https://github.com/pulumi/pulumi/pull/23417)
- [cli/convert] Resolve provider plugins through the Pulumi Registry when converting from a third-party source [#23490](https://github.com/pulumi/pulumi/pull/23490)
- [cli/neo] Treat affirmative replies such as "ok", "approve" and "go ahead" to `pulumi neo` approval prompts as approvals [#23450](https://github.com/pulumi/pulumi/pull/23450)
- [sdkgen] Allow provider objects to have string enumerations on their outputs [#23461](https://github.com/pulumi/pulumi/pull/23461)

### Miscellaneous

- [sdk/nodejs] Improve error logs when serialization fails [#21901](https://github.com/pulumi/pulumi/pull/21901)
## 3.245.0 (2026-06-04)

### Bug Fixes

- [engine] Download the HCL language runtime on demand instead of bundling it [#23356](https://github.com/pulumi/pulumi/pull/23356)
- [sdk/nodejs] Fix mergeOptions dropping onError hooks from ResourceOptions in the Node.js SDK
- [cli/auth] Delete shared temporary agent credentials when logging out

### Improvements

- [backend/diy] Update gocloud.dev to 0.46 and aws sdk to v2 [#23421](https://github.com/pulumi/pulumi/pull/23421)
- [cli] Show download and unpack progress when installing provider plugins [#https://github.com/pulumi/pulumi/issues/23408](https://github.com/pulumi/pulumi/pull/https://github.com/pulumi/pulumi/issues/23408)
- [cli/do] Expose the selected stack's organization and short name to PCL input files when running `pulumi do` inside a project
- [cli/do] Suggest similar tokens when an unknown token is passed to `pulumi do` [#23341](https://github.com/pulumi/pulumi/pull/23341)
- [cli/neo] Support up/down arrows to scroll through prompt history in `pulumi neo` [#23425](https://github.com/pulumi/pulumi/pull/23425)
- [cli/stack] Remame `pulumi stack init` to `new` [#23422](https://github.com/pulumi/pulumi/pull/23422)

### Miscellaneous

- [sdk/go] Remove "name" from plugin loading functions and require "Type" on Configure & DiffConfig calls [#23363](https://github.com/pulumi/pulumi/pull/23363)
## 3.244.0 (2026-05-28)

### Bug Fixes

- [cli/do] Fix top level flags like `--logtostderr` being recognized when using `pulumi do` [#23355](https://github.com/pulumi/pulumi/pull/23355)
- [cli/install] Distinguish multiple packages with the same plugin
- [engine] Fix snapshot integrity issue with `up --refresh`
- [engine] Forward all provider errors to error hooks for retry [#23347](https://github.com/pulumi/pulumi/pull/23347)
- [engine] Trace cancel RPCs sent to plugins during shutdown as children of the active operation instead of emitting separate root spans [#23362](https://github.com/pulumi/pulumi/pull/23362)
- [sdk/python] Merge requirements.txt into pyproject.toml when using uv without a project section [#23340](https://github.com/pulumi/pulumi/pull/23340)
## 3.243.0 (2026-05-22)


### Features

- [cli] Make the `pulumi project new -y` command write a minimal project file with no template
  [#22847](https://github.com/pulumi/pulumi/pull/22847)

- [cli] Allow coding agents to create claimable temporary accounts when not authenticated

- [cli] Suggest `pulumi neo` in `pulumi preview` and `pulumi up` diagnostics output
  [#23326](https://github.com/pulumi/pulumi/pull/23326)

- [sdk] Add `List` to the Go `plugin.Provider` interface, wired to the streaming `ResourceProvider.List` RPC
  [#23287](https://github.com/pulumi/pulumi/pull/23287)

- [sdkgen] Reserve the package names 'pulumi' and 'input' for internal use
  [#23321](https://github.com/pulumi/pulumi/pull/23321)

- [cli/cloud] Prefer text/markdown over JSON in `pulumi api` when an endpoint produces both
  [#22963](https://github.com/pulumi/pulumi/pull/22963)

- [cli/do] Add resource support to `pulumi do`
  [#23215](https://github.com/pulumi/pulumi/pull/23215)

- [cli/neo] Pressing Esc in `pulumi neo` now clears the input box when it has text; with an empty box, Esc still cancels the agent's current turn
  [#23299](https://github.com/pulumi/pulumi/pull/23299)

- [cli/new] Alias `pulumi new` to `pulumi project new`
  [#23265](https://github.com/pulumi/pulumi/pull/23265)


### Bug Fixes

- [cli] Require `--yes` to confirm `pulumi deployment cancel`, `pulumi stack schedule remove`, `pulumi org webhook remove`, and `pulumi stack webhook remove` when running non-interactively
  [#23264](https://github.com/pulumi/pulumi/pull/23264)

- [pcl] Don't silently ignore `...` in function arguments
  [#23309](https://github.com/pulumi/pulumi/pull/23309)

- [sdkgen/nodejs] Cache package references per-deployment in generated SDKs to fix concurrent inline programs
  [#23068](https://github.com/pulumi/pulumi/pull/23068)

- [backend/service] Error out when setting up journaler fails
  [#22671](https://github.com/pulumi/pulumi/pull/22671)


### Miscellaneous

- [cli/package] Update the `pulumi package add --agent` documentation hint to use `<type-token>` as the placeholder for the `/docs/...` URL
  [#23294](https://github.com/pulumi/pulumi/pull/23294)

- [cli/plugin] Rename plugin ls to list and rm to remove
  [#23291](https://github.com/pulumi/pulumi/pull/23291)

## 3.242.0 (2026-05-19)


### Features

- [cli] Add a `pulumi` package for npx support

- [cli] Add the `pulumi org member edit` command
  [#23235](https://github.com/pulumi/pulumi/pull/23235)

- [cli] Add the `pulumi org member remove` command
  [#23237](https://github.com/pulumi/pulumi/pull/23237)

- [cli/cloud] Add `pulumi deployment get` to retrieve details for a specific deployment
  [#23238](https://github.com/pulumi/pulumi/pull/23238)

- [cli/cloud] Add `pulumi insights account scan get <account> <scan-id>` to show the full workflow run for a single Insights scan
  [#23255](https://github.com/pulumi/pulumi/pull/23255)

- [cli/cloud] Add `pulumi insights account scan list <account>` to discover recent scan IDs to feed into `pulumi insights account scan log`
  [#23255](https://github.com/pulumi/pulumi/pull/23255)

- [cli/deployment] Add dedicated flags for each deployment setting
  [#23236](https://github.com/pulumi/pulumi/pull/23236)

- [cli/do] Add the start of `pulumi do`
  [#23176](https://github.com/pulumi/pulumi/pull/23176)

- [cli/neo] Add `--print`/`-p` to `pulumi neo` to run a single prompt non-interactively and print the agent's final response to stdout
  [#23245](https://github.com/pulumi/pulumi/pull/23245)


### Bug Fixes

- [cli/cloud] Fix `pulumi insights account scan log --all` to follow the server's pagination cursor through the end of the log, and render `--job/--step` mode as structured lines instead of an empty raw-string blob
  [#23256](https://github.com/pulumi/pulumi/pull/23256)

- [sdk] Close gzip.Writer in archiveTarGZIP to produce valid tar.gz output
  [#23240](https://github.com/pulumi/pulumi/pull/23240)

- [sdkgen/python] Fix usage of ArgsDict types in typed dictionaries
  [#23253](https://github.com/pulumi/pulumi/pull/23253)

## 3.241.0 (2026-05-18)


### Features

- [cli] Add `--output json` to `pulumi preview` for a structured JSON summary of the operation result
  [#22927](https://github.com/pulumi/pulumi/pull/22927)

- [cli] Add `--output json` to `pulumi refresh` for a structured JSON summary of the operation result
  [#22928](https://github.com/pulumi/pulumi/pull/22928)

- [cli] Add `--output json` to `pulumi destroy` for a structured JSON summary of the operation result
  [#22875](https://github.com/pulumi/pulumi/pull/22875)

- [cli] Add `pulumi stack schedule get` to retrieve the configuration of a scheduled action
  [#23153](https://github.com/pulumi/pulumi/pull/23153)

- [cli] Add `pulumi stack schedule list` to list all scheduled actions configured for a stack
  [#23153](https://github.com/pulumi/pulumi/pull/23153)

- [cli] Add `pulumi stack schedule new` to create a raw, drift, or TTL deployment schedule for a stack
  [#23153](https://github.com/pulumi/pulumi/pull/23153)

- [cli] Add `pulumi stack webhook delivery list` to list recent deliveries for a stack webhook
  [#23116](https://github.com/pulumi/pulumi/pull/23116)

- [cli] Add `pulumi stack webhook delivery redeliver` to redeliver a webhook event
  [#23118](https://github.com/pulumi/pulumi/pull/23118)

- [cli] Add `pulumi stack webhook edit` to update an existing stack webhook
  [#23139](https://github.com/pulumi/pulumi/pull/23139)

- [cli] Add `pulumi stack webhook new` to create a new stack webhook
  [#23101](https://github.com/pulumi/pulumi/pull/23101)

- [cli] Add `pulumi stack webhook remove` to delete a stack webhook
  [#23102](https://github.com/pulumi/pulumi/pull/23102)

- [cli] Add `pulumi org webhook delivery list` to list recent deliveries for an organization webhook
  [#23179](https://github.com/pulumi/pulumi/pull/23179)

- [cli] Add `pulumi org webhook edit` to update an organization webhook
  [#23179](https://github.com/pulumi/pulumi/pull/23179)

- [cli] Add `pulumi org webhook list` to list all webhooks configured for an organization
  [#23174](https://github.com/pulumi/pulumi/pull/23174)

- [cli] Add `pulumi org webhook new` to create a new organization webhook
  [#23172](https://github.com/pulumi/pulumi/pull/23172)

- [cli] Add `pulumi org webhook ping` to send a test ping to an organization webhook
  [#23179](https://github.com/pulumi/pulumi/pull/23179)

- [cli] Add `pulumi org webhook remove` to delete an organization webhook
  [#23177](https://github.com/pulumi/pulumi/pull/23177)

- [cli] Add `pulumi stack drift list` to list drift detection runs for a stack
  [#23159](https://github.com/pulumi/pulumi/pull/23159)

- [cli] Add `pulumi stack drift status` to show the drift detection status for a stack
  [#23161](https://github.com/pulumi/pulumi/pull/23161)

- [cli] Add `pulumi stack schedule edit` to update an existing scheduled deployment action
  [#23153](https://github.com/pulumi/pulumi/pull/23153)

- [cli] Add `pulumi stack schedule remove` to delete a scheduled deployment action
  [#23153](https://github.com/pulumi/pulumi/pull/23153)

- [cli] Add `pulumi audit-log export` command
  [#23212](https://github.com/pulumi/pulumi/pull/23212)

- [cli] Add `pulumi org audit-log list`
  [#23211](https://github.com/pulumi/pulumi/pull/23211)

- [cli] Add `pulumi policy compliance list` to list compliance results grouped by entity
  [#23209](https://github.com/pulumi/pulumi/pull/23209)

- [cli] Add `pulumi policy group new` command to allow creating new policy groups
  [#23202](https://github.com/pulumi/pulumi/pull/23202)

- [cli] Add the `pulumi policy issue get` command
  [#23200](https://github.com/pulumi/pulumi/pull/23200)

- [cli/cloud] Add `pulumi insights account list` to list Insights accounts in an organization
  [#23091](https://github.com/pulumi/pulumi/pull/23091)

- [cli/cloud] Add `pulumi insights account new` to create a Pulumi Insights account
  [#23093](https://github.com/pulumi/pulumi/pull/23093)

- [cli/cloud] Add `pulumi insights account scan log` to fetch log output for a Pulumi Insights scan
  [#23092](https://github.com/pulumi/pulumi/pull/23092)

- [cli/cloud] Add `pulumi insights account scan` to trigger a resource discovery scan for an Insights account
  [#23094](https://github.com/pulumi/pulumi/pull/23094)

- [cli/cloud] Implement `pulumi stack history events` to retrieve engine events for a Pulumi Cloud update
  [#23109](https://github.com/pulumi/pulumi/pull/23109)

- [cli/cloud] Add `pulumi deployment cancel` to terminate an in-progress deployment
  [#23164](https://github.com/pulumi/pulumi/pull/23164)

- [cli/cloud] Add `pulumi org member list` to list the members of an organization
  [#23170](https://github.com/pulumi/pulumi/pull/23170)

- [cli/cloud] Add `pulumi org usage get` to fetch the resources-under-management summary for an organization
  [#23166](https://github.com/pulumi/pulumi/pull/23166)

- [cli/cloud] Add `pulumi org role assign` to assign a custom role to a team
  [#23117](https://github.com/pulumi/pulumi/pull/23117)

- [cli/cloud] Add `pulumi org role edit` to update a custom role's name, description, or permission tree
  [#23117](https://github.com/pulumi/pulumi/pull/23117)

- [cli/cloud] Add `pulumi org role list` to list custom roles for an organization
  [#23117](https://github.com/pulumi/pulumi/pull/23117)

- [cli/cloud] Add `pulumi org role new` to create a custom role from a permission descriptor JSON file
  [#23117](https://github.com/pulumi/pulumi/pull/23117)

- [cli/cloud] Add `pulumi org role remove` to delete a custom role from an organization
  [#23117](https://github.com/pulumi/pulumi/pull/23117)

- [cli/env] Update esc to v0.24.0
  [#23213](https://github.com/pulumi/pulumi/pull/23213)

- [cli/neo] Show tool call arguments and results in `pulumi neo` via a `ctrl+o` overlay
  [#23075](https://github.com/pulumi/pulumi/pull/23075)

- [cli/neo] Multi-line input in `pulumi neo` - Enter sends, Shift+Enter / Alt+Enter / Ctrl+J / trailing `\` insert a newline
  [#23151](https://github.com/pulumi/pulumi/pull/23151)

- [cli/neo] Make `pulumi neo` visible by default; the `PULUMI_EXPERIMENTAL` gate has been removed
  [#23228](https://github.com/pulumi/pulumi/pull/23228)

- [cli/policy] Add `pulumi policy group edit` to edit policy groups
  [#23206](https://github.com/pulumi/pulumi/pull/23206)

- [cli/policy] Add `pulumi policy group remove` command to remove policies
  [#23208](https://github.com/pulumi/pulumi/pull/23208)

- [cli/policy] Add the `pulumi policy group get` command
  [#23203](https://github.com/pulumi/pulumi/pull/23203)


### Bug Fixes

- [cli] Add `pulumi policy issue list` command
  [#23198](https://github.com/pulumi/pulumi/pull/23198)

- [cli] Fix `pulumi org role list` to send the `uxPurpose` query parameter the service requires
  [#23231](https://github.com/pulumi/pulumi/pull/23231)

- [engine] Fix `pulumi import` dropping map entries whose value matched the enum member of a `Union<Input<Enum<T>>, ...>` element type
  [#23190](https://github.com/pulumi/pulumi/pull/23190)

- [cli/cloud] Surface a clear error when `pulumi api --all` is used against an endpoint whose response is not paginatable, instead of silently emitting an empty array
  [#23191](https://github.com/pulumi/pulumi/pull/23191)
  [#23128](https://github.com/pulumi/pulumi/pull/23128)

- [cli/cloud] `pulumi deployment settings edit` no longer clears fields that the patch does not mention
  [#23217](https://github.com/pulumi/pulumi/pull/23217)

- [cli/import] Generate PCL for asset and archive inputs when importing resources, instead of returning a "NYI" error
  [#22938](https://github.com/pulumi/pulumi/pull/22938)

- [cli/import] Preserve asset/archive/resource-reference values inside map and array inputs, and HCL-escape map keys containing `${` or `%{` template sequences
  [#23222](https://github.com/pulumi/pulumi/pull/23222)

- [cli/install] Hint at adding a `.git` / `_git` when VCS URL resolution fails
  [#22831](https://github.com/pulumi/pulumi/pull/22831)

- [cli/neo] Transparently reconnect the Neo event stream after a transient network drop, resuming from the last seen event ID
  [#23134](https://github.com/pulumi/pulumi/pull/23134)

- [cli/neo] Show `preparing` in the live preview/up block until the first resource arrives
  [#23155](https://github.com/pulumi/pulumi/pull/23155)

- [cli/new] Support specific versions when using registry-backed templates with `pulumi new`
  [#22909](https://github.com/pulumi/pulumi/pull/22909)

## 3.239.0 (2026-05-14)


### Features

- [cli] Add `--output json` to `pulumi import` for a structured JSON summary of the operation result
  [#22929](https://github.com/pulumi/pulumi/pull/22929)

- [cli] Add `pulumi stack get` to retrieve detailed information about a stack
  [#23106](https://github.com/pulumi/pulumi/pull/23106)

- [cli] Add `pulumi stack webhook get` to inspect a single stack webhook
  [#23088](https://github.com/pulumi/pulumi/pull/23088)

- [cli] Add `pulumi stack webhook ping` to send a test ping to a stack webhook

- [cli/cloud] Add `pulumi deployment list` to list deployment executions for a stack
  [#23114](https://github.com/pulumi/pulumi/pull/23114)

- [sdkgen] Validate that schema names can't conflict with module paths
  [#22956](https://github.com/pulumi/pulumi/pull/22956)


### Bug Fixes

- [engine] Fix batch encrypt/decrypt errors being silently dropped
  [#23149](https://github.com/pulumi/pulumi/pull/23149)

- [cli/cloud] Fix `pulumi api` help examples that referenced non-existent operation IDs and response fields
  [#23125](https://github.com/pulumi/pulumi/pull/23125)

## 3.238.0 (2026-05-13)


### Features

- [cli] Add a `--language` flag to `pulumi package add` to run outside a Pulumi project or plugin
  [#22791](https://github.com/pulumi/pulumi/pull/22791)

- [cli] Add `--output json` to `pulumi up` for a structured JSON summary of the operation result
  [#22870](https://github.com/pulumi/pulumi/pull/22870)

- [cli] Recommend `pulumi cloud api describe` in `pulumi cloud api --help` to verify operation parameters before calling
  [#22881](https://github.com/pulumi/pulumi/pull/22881)

- [cli] Add `pulumi stack webhook list` to list all webhooks configured for a stack
  [#23082](https://github.com/pulumi/pulumi/pull/23082)

- [cli/cloud] Rename `pulumi cloud api` to `pulumi api`
  [#22970](https://github.com/pulumi/pulumi/pull/22970)

- [cli/cloud] Add `pulumi insights resource get` to look up a single resource discovered by Pulumi Insights
  [#23077](https://github.com/pulumi/pulumi/pull/23077)

- [cli/cloud] Add `pulumi template list` to list registry-backed templates
  [#23074](https://github.com/pulumi/pulumi/pull/23074)

- [cli/cloud] Rename the `--format` flag to `--output` on `pulumi api` and its subcommands
  [#23072](https://github.com/pulumi/pulumi/pull/23072)

- [cli/cloud] Add `pulumi insights resource search` to search for resources discovered by Pulumi Insights
  [#23087](https://github.com/pulumi/pulumi/pull/23087)

- [cli/engine] Add `--skip-plugin-pre-install` to skip up-front plugin installation

- [engine] Fail the deployment when an after hook fails
  [#22935](https://github.com/pulumi/pulumi/pull/22935)

- [cli/neo] Render the agent's TODO list in the `pulumi neo` TUI
  [#22864](https://github.com/pulumi/pulumi/pull/22864)

- [cli/neo] Add `--approval-mode` and `--permission-mode` flags to `pulumi neo`, with Ctrl+A and Ctrl+R hotkeys to switch modes mid-session
  [#22950](https://github.com/pulumi/pulumi/pull/22950)

- [cli/package] When invoked by an AI coding agent, print `pulumi api` pointers after `pulumi package add` and `pulumi package gen-sdk`
  [#22904](https://github.com/pulumi/pulumi/pull/22904)

- [pkg/testing] Recognize the `hcl` and `pcl` runtimes in `integration.ProgramTest`
  [#23018](https://github.com/pulumi/pulumi/pull/23018)

- [pkg/testing] Add `l1-config-types-optional` conformance test for PCL's `optional` type constructor
  [#23108](https://github.com/pulumi/pulumi/pull/23108)


### Bug Fixes

- [backend/diy] Minify JSON persisted by the DIY backend for checkpoints, history, and stack tags
  [#22245](https://github.com/pulumi/pulumi/pull/22245)

- [cli/import] Ignore property values that do not conform to the schema in maps
  [#23076](https://github.com/pulumi/pulumi/pull/23076)

- [cli/import] Stop dropping map values whose element type is a union of Input-wrapped types during HCL2 import

- [cli/neo] Use the selected stack's organization when starting a `pulumi neo` task instead of the user's default organization
  [#22951](https://github.com/pulumi/pulumi/pull/22951)

- [cli/neo] Include the failure reason in `pulumi_preview` and `pulumi_up` tool results when they fail, so the agent can react instead of seeing a blank error
  [#22948](https://github.com/pulumi/pulumi/pull/22948)

- [cli/neo] Retry `pulumi neo` task creation without the attached stack when the backend rejects it with an "invalid entities" error
  [#22945](https://github.com/pulumi/pulumi/pull/22945)

- [cli/neo] Surface the failure reason when a `filesystem` tool call fails, instead of returning an empty result to the agent
  [#23019](https://github.com/pulumi/pulumi/pull/23019)

- [cli/package] Use `--output=markdown` (not the renamed-away `--format=markdown`) in the `pulumi api` pointers printed by `pulumi package add` and `pulumi package gen-sdk`
  [#23098](https://github.com/pulumi/pulumi/pull/23098)

- [programgen/pcl] Stop reporting spurious circular references when an `ignoreChanges`, `hideDiffs`, `replaceOnChanges`, or `additionalSecretOutputs` entry shares a name with a top-level node
  [#22931](https://github.com/pulumi/pulumi/pull/22931)

- [sdk/python] Speed up python program resolution by using a set instead of deque to track outputs
  [#22946](https://github.com/pulumi/pulumi/pull/22946)


### Miscellaneous

- [cli/neo] Tag Neo tasks created from the CLI with a `cli` source so the service can attribute their origin
  [#23099](https://github.com/pulumi/pulumi/pull/23099)

- [sdk/nodejs] Add registerPackage helper to cache package references per deployment
  [#23014](https://github.com/pulumi/pulumi/pull/23014)

## 3.237.0 (2026-05-08)


### Features

- [cli] Include the running command name and detected AI agent (when present) in the User-Agent header on Pulumi Cloud API requests
  [#22908](https://github.com/pulumi/pulumi/pull/22908)

- [engine] Include `result` on the summary engine event
  [#22883](https://github.com/pulumi/pulumi/pull/22883)

- [sdkgen] Eagerly error on schemas with unconstructable types
  [#22890](https://github.com/pulumi/pulumi/pull/22890)

- [cli/cloud] Auto-fill `lang` and `os` query parameters on `pulumi cloud api` GET/HEAD requests when the matched OpenAPI operation declares them and the caller hasn't supplied them
  [#22726](https://github.com/pulumi/pulumi/pull/22726)

- [cli/package] Add `pulumi package new` to bootstrap a Pulumi package from a template
  [#22837](https://github.com/pulumi/pulumi/pull/22837)


### Bug Fixes

- [cli] Add blank-line gaps between `pulumi neo` TUI conversation blocks
  [#22846](https://github.com/pulumi/pulumi/pull/22846)

- [cli/import] Preserve `__`-prefixed keys when generating PCL for imported resource state, so provider-defined payloads round-trip correctly
  [#22856](https://github.com/pulumi/pulumi/pull/22856)

- [cli/neo] Render `ux__ask_user` clarifying questions as questions instead of approval prompts
  [#22862](https://github.com/pulumi/pulumi/pull/22862)

- [cli/neo] Fix a panic when cancelling a `pulumi neo` session
  [#22898](https://github.com/pulumi/pulumi/pull/22898)

- [cli/neo] Render every assistant message in the TUI scrollback so multi-turn commentary no longer disappears between tool calls

- [cli/neo] Return the bare stack name and canonical project name from `pulumi_preview` and `pulumi_up` tool results instead of echoing the raw input
  [#22891](https://github.com/pulumi/pulumi/pull/22891)

- [codegen/pcl] Stop reporting spurious circular references when an `ignoreChanges`, `hideDiffs`, `replaceOnChanges`, or `additionalSecretOutputs` entry shares a name with a top-level node
  [#22916](https://github.com/pulumi/pulumi/pull/22916)

- [programgen/pcl] Fix PCL binder panic when a conditional mixes a Promise-typed branch with a try() branch
  [#22907](https://github.com/pulumi/pulumi/pull/22907)

- [sdk/python] Support `NotRequired`, `Required` and `total=False` in TypedDicts for component resource arg types
  [#22858](https://github.com/pulumi/pulumi/pull/22858)


### Miscellaneous

- [cli/cloud] Auto-fit `pulumi cloud api list` table to terminal width and replace the
`tabular` table renderer with `go-pretty`

  [#22874](https://github.com/pulumi/pulumi/pull/22874)

- [sdk/nodejs] Test on Node.js 26 and drop 20
  [#22872](https://github.com/pulumi/pulumi/pull/22872)

## 3.236.0 (2026-05-06)

## 3.235.0 (2026-05-05)


### Features

- [cli] Add `pulumi logs decrypt` command for viewing logs
  [#22523](https://github.com/pulumi/pulumi/pull/22523)

- [cli] Bundle the `hcl` language host (from pulumi-labs/pulumi-hcl)
  [#22807](https://github.com/pulumi/pulumi/pull/22807)

- [cli] Automatically install the `hcl` converter from pulumi-labs/pulumi-hcl when running `pulumi convert --from hcl`
  [#22816](https://github.com/pulumi/pulumi/pull/22816)

- [pcl] Add `read` blocks to PCL to read resources via ID and query instead of registering them
  [#22641](https://github.com/pulumi/pulumi/pull/22641)

- [cli/cloud] Add `pulumi cloud api <op-or-path>` for calling any Pulumi Cloud API
endpoint, with `--field`/`--header`/`--input`/`--body` flag handling, path
template binding, content negotiation via `--format`, and `--dry-run`

  [#22771](https://github.com/pulumi/pulumi/pull/22771)

- [cli/cloud] Add `--paginate` to `pulumi cloud api`: follow continuation cursors,
accumulate items into a single JSON envelope, and surface progress
events to stderr with `--emit-events` (page, complete, truncated,
partial_failure, cancelled).

  [#22772](https://github.com/pulumi/pulumi/pull/22772)


### Bug Fixes

- [cli] Fix the `pulumi neo` shell tool to honor the agent-supplied `timeout` and to terminate the whole process tree (and unblock cmd.Wait) when the deadline fires, so commands like `kubectl logs -f` no longer hang Neo indefinitely.
  [#22820](https://github.com/pulumi/pulumi/pull/22820)

- [cli] Surface the error and exit when `pulumi neo` fails to create the underlying task, instead of leaving the TUI stuck in `Thinking…`
  [#22825](https://github.com/pulumi/pulumi/pull/22825)

- [codegen/go] Correctly generate `[]pulumi.Asset` & `[]pulumi.Archive`
  [#22827](https://github.com/pulumi/pulumi/pull/22827)

- [cli/neo] Exit cleanly when the user presses Ctrl+C twice in `pulumi neo` instead of hanging until a third press
  [#22821](https://github.com/pulumi/pulumi/pull/22821)

- [engine] The engine now caches schemas at `PULUMI_HOME/schemas`, and will cache for parameterised packages as well
  [#22812](https://github.com/pulumi/pulumi/pull/22812)

- [sdk-python] Preserve `__`-prefixed keys (e.g. `__type` discriminators) across RPC deserialization, matching the behavior of the other language SDKs
  [#22834](https://github.com/pulumi/pulumi/pull/22834)

- [programgen/{nodejs,python}] Fix programgen to emit the right `length` check for string length
  [#22802](https://github.com/pulumi/pulumi/pull/22802)


### Miscellaneous

- [cli] Replace the Pulumipus mascot in the `pulumi neo` welcome banner with new Neo-branded ASCII art.
  [#22817](https://github.com/pulumi/pulumi/pull/22817)

## 3.234.0 (2026-05-01)


### Features

- [cli/cloud] Add `pulumi cloud api describe` for inspecting the parameters, request
body, and response schema of any Pulumi Cloud API operation, with
text, markdown, and JSON output

  [#22770](https://github.com/pulumi/pulumi/pull/22770)

- [cli/cloud] Add `pulumi cloud api list` for browsing every endpoint exposed by the Pulumi
Cloud OpenAPI spec, with table and JSON output

  [#22769](https://github.com/pulumi/pulumi/pull/22769)


### Bug Fixes

- [engine] Revert changes to property path parsing that resulted in errors for currently valid paths

## 3.233.0 (2026-04-30)


### Features

- [auto/python] Expose the auto-generated Pulumi CLI interface as `workspace.cli_api`
  [#22638](https://github.com/pulumi/pulumi/pull/22638)

- [cli] Add encrypted logging to ~/.pulumi/logs; use the PULUMI_ENABLE_AUTOMATIC_LOGGING feature flag to turn it on
  [#22494](https://github.com/pulumi/pulumi/pull/22494)

- [cli] Implement the `filesystem__grep` and `filesystem__content_replace` local tools
for `pulumi neo`. `grep` runs a regex search across files in the project root
with an optional `include` glob filter and returns results in `path:lineno: line`
form. `content_replace` performs a literal multi-file search-and-replace with a
`file_pattern` glob and `dry_run` preview mode. Both tools skip binary files,
hidden directories, and `node_modules`, and reject paths outside the project
root. Their input schemas match the cloud-side tool definitions.

  [#22655](https://github.com/pulumi/pulumi/pull/22655)

- [cli] Add `pulumi_preview` and `pulumi_up` as local tools for the experimental `pulumi neo`
agent. The Neo TUI renders a persistent bordered block for each operation that
streams changed resources and diagnostics as the engine runs and finalizes with a
summary of the op counts. Hidden behind PULUMI_EXPERIMENTAL.

  [#22697](https://github.com/pulumi/pulumi/pull/22697)

- [engine] Add `List` to the provider protocol and schema
  [#22693](https://github.com/pulumi/pulumi/pull/22693)


### Bug Fixes

- [engine] Return a clear error when two installed plugins claim the same default provider package name (for example, a native `scaleway` provider alongside a `terraform-provider` bridge parameterized as `scaleway`) instead of panicking with "Should not have seen an older plugin if sorting is correct!"
  [#22679](https://github.com/pulumi/pulumi/pull/22679)

- [programgen] Do not wrap a `call(...)` on a method whose return type is marked plain in an Output. Previously
PCL bound every method call's return type as `Output<T>`, which caused downstream program-gen
to emit broken `.apply(...)`/`.ApplyT(...)` traversals against plain struct returns (e.g.
methods with `liftSingleValueMethodReturns=true` or `ReturnTypePlain=true`).

  [#22696](https://github.com/pulumi/pulumi/pull/22696)

- [backend/diy] When using a backend url containing creds (e.g. PostgreSQL conn string), mask user:pass as in lock-related error messages
  [#22701](https://github.com/pulumi/pulumi/pull/22701)

- [codegen/go] Generate unqualified `Provider` references for the package's own provider resource. Previously
the Go codegen always emitted `<pkg>.Provider` even when the reference appeared inside `<pkg>`
itself, producing identifiers that would not compile. Affects generated code for method return
types (and other schema positions) that reference `pulumi:providers:<pkg>`.

  [#22696](https://github.com/pulumi/pulumi/pull/22696)

- [codegen/nodejs] Generate unqualified `Provider` references for the package's own provider resource when emitting
TypeScript code inside that package. Previously the generator always qualified the name as
`<pkg>.Provider`, which does not resolve when no `<pkg>` namespace import is in scope.

  [#22696](https://github.com/pulumi/pulumi/pull/22696)

- [codegen/nodejs] Import the correct class name for a provider resource. Imports for `pulumi:providers:<pkg>` used
the title-cased package name instead of `Provider`, producing a phantom identifier that clashed
with the containing package's component/resource classes.

  [#22696](https://github.com/pulumi/pulumi/pull/22696)

- [programgen/nodejs] Emit `await` for `call(...)` invocations of methods whose return type is marked plain, and
force the generated program into an async `export = async () => ...` wrapper whenever such a
call is present. The Node SDK returns `Promise<T>` for plain methods; previously program-gen
used the result directly, which did not match its runtime type.

  [#22696](https://github.com/pulumi/pulumi/pull/22696)

- [codegen/python] Avoid a self-import (`import pulumi_<pkg>` inside `pulumi_<pkg>/<module>.py`) when referencing
the package's own provider resource. Python referenced the Provider as `pulumi_<pkg>.Provider`
even inside that package, which caused a circular import at runtime.

  [#22696](https://github.com/pulumi/pulumi/pull/22696)

- [sdk/python] Reduce internal `Output[T]` data to a single `asyncio.Future`
  [#22661](https://github.com/pulumi/pulumi/pull/22661)

- [sdkgen/{nodejs,python}] Generate optional input types that accept undefined/None values
  [#22552](https://github.com/pulumi/pulumi/pull/22552)


### Miscellaneous

- [auto/go] Drop the "With" prefix from generated option helpers so they match the naming of the existing optXxx packages
  [#22682](https://github.com/pulumi/pulumi/pull/22682)

## 3.232.0 (2026-04-22)


### Features

- [cli] Add an experimental `pulumi neo` command that creates a Pulumi Neo agent task in CLI
tool-execution mode and runs the local tool loop. Filesystem and shell tool calls
issued by the agent run on the user's machine in their working directory; the
interactive chat continues to happen in the Pulumi Console at the URL the command
prints. Hidden behind PULUMI_EXPERIMENTAL.

  [#22473](https://github.com/pulumi/pulumi/pull/22473)

- [cli] Add support for handling user approval requests in the `pulumi neo` terminal UI.
When the agent requests confirmation for a sensitive action, the TUI prompts the
user and forwards their response back to the Pulumi Console. Hidden behind
PULUMI_EXPERIMENTAL.

  [#22589](https://github.com/pulumi/pulumi/pull/22589)

- [cli] Add an interactive terminal UI for `pulumi neo` built with bubbletea, rendering
agent messages, tool calls, and streaming output in the terminal alongside the
Pulumi Console session. Hidden behind PULUMI_EXPERIMENTAL.

  [#22570](https://github.com/pulumi/pulumi/pull/22570)

- [cli] Switch logging library from glog to slog.

BREAKING: any `if logging.V(x) {` need to be changed to `if logging.V(x).Enabled()`

  [#22548](https://github.com/pulumi/pulumi/pull/22548)

- [cli] Add a plan-mode toggle to the `pulumi neo` TUI, bound to Shift+Tab. When
plan mode is on, Neo explores and asks questions without writing files,
running `pulumi up`, or opening PRs, and surfaces an approved plan via a
dedicated approval gate. The toggle must be set before the first message
(plan mode is task-level on the wire); approving the proposed plan exits
plan mode automatically.

  [#22634](https://github.com/pulumi/pulumi/pull/22634)

- [cli] The `pulumi neo` TUI now drives its "thinking" spinner off a single declarative
rule (the spinner stays on until a final event — final assistant message, approval
request, cancellation, or error — lands), so the indicator no longer flickers off
when the agent hands off tool calls to the CLI or when streaming text arrives
between tools. Press `Esc` during a turn to ask the agent to cancel; the label
switches to "Cancelling..." until the backend acknowledges.

  [#22637](https://github.com/pulumi/pulumi/pull/22637)

- [cli] `pulumi neo` now executes the `edit` filesystem tool locally, matching the schema
and response wording of the upstream mcp-claude-code tool so the agent sees
identical output whether the call ran on Cloud or CLI. `edit` performs exact-string
replacement with occurrence-count validation, and creates a new file when the
target is missing and `old_string` is empty.

  [#22654](https://github.com/pulumi/pulumi/pull/22654)


### Bug Fixes

- [cli] Render user messages in the `pulumi neo` TUI as soon as they're submitted
instead of waiting for the Pulumi Cloud event stream to echo them back.
The initial prompt passed on the command line also appears in the
transcript at startup. Self-echoes from the server are de-duplicated;
user input that originated from another client (e.g. the web UI on the
same task) still renders.

  [#22629](https://github.com/pulumi/pulumi/pull/22629)

- [cli] Wrap warnings, errors, and user-message bubbles to the terminal width in the
`pulumi neo` TUI. Previously these blocks rendered as single long lines that
were clipped at the right edge of the viewport. On resize, all width-dependent
transcript blocks (user messages, warnings, errors, assistant messages) now
reflow to the new terminal width.

  [#22635](https://github.com/pulumi/pulumi/pull/22635)

- [cli/policy] Fix `policy ls` to use the default org name, not username
  [#22656](https://github.com/pulumi/pulumi/pull/22656)

- [engine] Fix provider registry race condition in parallel delete-before-replace
  [#21487](https://github.com/pulumi/pulumi/pull/21487)

- [engine] Signal providers to cancel before closing them during replacement

- [sdkgen] Error on 'id' in state inputs
  [#22636](https://github.com/pulumi/pulumi/pull/22636)

- [programgen/python] Add necessary casts between types in generated programs
  [#22567](https://github.com/pulumi/pulumi/pull/22567)

- [sdkgen/go] Fix caching of package references to be per-deployment not per-process
  [#22170](https://github.com/pulumi/pulumi/pull/22170)


### Miscellaneous

- [java] Upgrade java to v1.25.0
  [#22673](https://github.com/pulumi/pulumi/pull/22673)

- [auto/go] Generate command methods for the Go Automation API codegen
  [#22612](https://github.com/pulumi/pulumi/pull/22612)

- [sdk] Clarify docs on the `remote` parameter of `ComponentResource` / `Resource` in the Node and Python SDKs
  [#22603](https://github.com/pulumi/pulumi/pull/22603)

- [sdk/dotnet] Upgrade dotnet to v3.103.1
  [#22676](https://github.com/pulumi/pulumi/pull/22676)

- [yaml] Upgrade yaml to v1.32.0
  [#22674](https://github.com/pulumi/pulumi/pull/22674)

## 3.231.0 (2026-04-16)


### Features

- [cli] Auto-detect Mercurial repository metadata for `pulumi up` / `pulumi preview` updates, mirroring existing Git support
  [#22618](https://github.com/pulumi/pulumi/pull/22618)

- [engine] Send Cancel RPC to plugins on host close for graceful shutdown
  [#22569](https://github.com/pulumi/pulumi/pull/22569)

- [engine] Pass resource options to hooks through the engine
  [#22582](https://github.com/pulumi/pulumi/pull/22582)

- [engine] Add GetDeploymentInfo to the resource monitor service

- [auto/go] Add `New` command to Automation API
  [#22439](https://github.com/pulumi/pulumi/pull/22439)

- [auto/{go,nodejs,python}] Add --diff to automation api for destroy
  [#22563](https://github.com/pulumi/pulumi/pull/22563)

- [auto/python] Add `new` command to Automation API
  [#22439](https://github.com/pulumi/pulumi/pull/22439)

- [pcl] Support for resource hooks in PCL
  [#22365](https://github.com/pulumi/pulumi/pull/22365)

- [sdk-nodejs] Warn when a non-ComponentResource class is passed in the explicit `components` list to `componentProviderHost`
  [#22619](https://github.com/pulumi/pulumi/pull/22619)

- [sdk-python] Warn when a non-ComponentResource class is passed in the explicit `components` list to `component_provider_host`
  [#22619](https://github.com/pulumi/pulumi/pull/22619)

- [cli/import] Add support for providers to be defined in the same import file as their users
  [#21671](https://github.com/pulumi/pulumi/pull/21671)

- [cli/policy] ESC environment support for local policy packs
  [#22495](https://github.com/pulumi/pulumi/pull/22495)

- [sdk/nodejs] Support package.yaml when using pnpm
  [#22491](https://github.com/pulumi/pulumi/pull/22491)

- [sdk/python] Add function decorator variants for resource and error hooks
  [#22519](https://github.com/pulumi/pulumi/pull/22519)


### Bug Fixes

- [auto/{nodejs,python}] Support --run-program for inline programs with preview_refresh/destroy

- [backend/diy] Remove state lock for destroy and import with preview only for diy backend
  [#22561](https://github.com/pulumi/pulumi/pull/22561)

- [engine] Fix snapshot integrity error with component/provider resources in refresh --run-program
  [#21817](https://github.com/pulumi/pulumi/pull/21817)

- [pcl] Type list and tuple indices as integers not numbers
  [#22592](https://github.com/pulumi/pulumi/pull/22592)

- [pcl] Builtin functions element and range take int parameters not numbers
  [#22597](https://github.com/pulumi/pulumi/pull/22597)

- [programgen/{go,nodejs,python}] Fix some cases of name conflicts in program gen not being handled correctly
  [#22556](https://github.com/pulumi/pulumi/pull/22556)

- [programgen/nodejs] Add necessary casts between types in generated programs
  [#22557](https://github.com/pulumi/pulumi/pull/22557)

- [programgen/{nodejs,python}] Fix imports of camelCase modules
  [#22536](https://github.com/pulumi/pulumi/pull/22536)

- [sdk/python] Support Input[Optional[T]] in Python runtime type unwrapping
  [#22553](https://github.com/pulumi/pulumi/pull/22553)

- [sdkgen] Warn about modules nested under the index module which are not supported
  [#22531](https://github.com/pulumi/pulumi/pull/22531)


### Miscellaneous

- [java] Upgrade java to v1.24.0
  [#22615](https://github.com/pulumi/pulumi/pull/22615)

- [yaml] Upgrade yaml to v1.31.1
  [#22610](https://github.com/pulumi/pulumi/pull/22610)

- [sdk/dotnet] Upgrade dotnet to v3.103.0
  [#22614](https://github.com/pulumi/pulumi/pull/22614)

- [sdk/nodejs] Replace `got` by `fetch`
  [#22533](https://github.com/pulumi/pulumi/pull/22533)

## 3.230.0 (2026-04-08)


### Features

- [cli] Detect AI agents and send in update metadata
  [#22497](https://github.com/pulumi/pulumi/pull/22497)

- [auto/nodejs] Add "org" commands (get-default, set-default, search, search ai) to the auto-generated interface
  [#22395](https://github.com/pulumi/pulumi/pull/22395)

- [auto/nodejs] Add "new" command to the auto-generated interface
  [#22421](https://github.com/pulumi/pulumi/pull/22421)

- [sdk/{nodejs,python}] Add Cancel handler to Python & Node.js providers
  [#22516](https://github.com/pulumi/pulumi/pull/22516)

- [cli/policy] Add ESC environment resolution for policy packs
  [#22425](https://github.com/pulumi/pulumi/pull/22425)


### Bug Fixes

- [auto/go] Insert --non-interactive flag before "--" positional separator to avoid misinterpretation as a positional argument
  [#22462](https://github.com/pulumi/pulumi/pull/22462)

- [ci] Add code coverage collection for Node.js automation tools tests
  [#22412](https://github.com/pulumi/pulumi/pull/22412)

- [pcl] Allow key indexing into a map of resources created by range
  [#22498](https://github.com/pulumi/pulumi/pull/22498)

- [programgen/go] Fix an issue with formatted index modules not importing correctly

- [cli/state] Check for Pulumi.yaml projects and `backend` option in `state upgrade`
  [#22483](https://github.com/pulumi/pulumi/pull/22483)

- [sdk/go] Fix Go program generation for ternary expressions inside apply callbacks, add Go predeclared identifiers to reserved words, handle optional list types in union type codegen, and fix unmarshalOutput for known outputs with null elements.
  [#22460](https://github.com/pulumi/pulumi/pull/22460)

- [sdk/nodejs] Fix inherited input properties missing from component schema when args interface extends another interface
  [#22446](https://github.com/pulumi/pulumi/pull/22446)

- [sdk/python] Fix inherited input properties missing from component schema when args class inherits from a base class
  [#22484](https://github.com/pulumi/pulumi/pull/22484)


### Miscellaneous

- [java] Upgrade java to v1.23.0

- [sdk/dotnet] Upgrade dotnet to v3.102.1

- [yaml] Upgrade to v1.31.0
  [#22501](https://github.com/pulumi/pulumi/pull/22501)

- [programgen/{dotnet,go,java,nodejs,pcl,python,yaml}] Remove `mimeType` & `readDir` from PCL
  [#22449](https://github.com/pulumi/pulumi/pull/22449)

## 3.229.0 (2026-04-02)


### Features

- [auto/python] Add org get-default and set-default commands to Automation API

- [backend/diy] Avoid unnecessary S3 bucket HEAD calls to improve performance
  [#22373](https://github.com/pulumi/pulumi/pull/22373)

- [cli] Allow TRACEPARENT to be set for CLI invocations, parenting the pulumi spans under an existing parent span
  [#22369](https://github.com/pulumi/pulumi/pull/22369)

- [cli/display] Add `--urns` flag to display full resource URNs instead of short names in preview, up, destroy, refresh, import, and watch commands
  [#22007](https://github.com/pulumi/pulumi/pull/22007)

- [pcl] Type integer literals as integers rather than numbers in PCL
  [#22268](https://github.com/pulumi/pulumi/pull/22268)

- [pcl] Support parameterized providers in PCL
  [#22251](https://github.com/pulumi/pulumi/pull/22251)

- [protobuf] Add RunPlugin2 bidirectional streaming RPC to LanguageRuntime proto
  [#22389](https://github.com/pulumi/pulumi/pull/22389)

- [yaml] Update YAML runtime to 1.30.2
  [#22426](https://github.com/pulumi/pulumi/pull/22426)

- [sdk/go] Add org get-default and set-default commands to Automation API

- [sdk/nodejs] Modernize generated tsconfig.json to align with TypeScript defaults
  [#22370](https://github.com/pulumi/pulumi/pull/22370)

- [cli/policy] Add a new `policy analyze` command to run a policy pack against existing state
  [#22250](https://github.com/pulumi/pulumi/pull/22250)


### Bug Fixes

- [backend/diy] Remove state lock for refresh --preview-only for diy backend
  [#22385](https://github.com/pulumi/pulumi/pull/22385)

- [cli] Fix OTEL flushing on provider shutdown
  [#22358](https://github.com/pulumi/pulumi/pull/22358)

- [cli/display] Fix deadlock in message renderer when cancelling an operation
  [#22433](https://github.com/pulumi/pulumi/pull/22433)

- [engine] Fix `--include` and `--exclude` not working for program-based refresh (RefreshV2)
  [#22404](https://github.com/pulumi/pulumi/pull/22404)

- [engine] Parallelize plugin cancellation in SignalCancellation
  [#22431](https://github.com/pulumi/pulumi/pull/22431)

- [pcl] Fix looking up variables in parent scopes
  [#22379](https://github.com/pulumi/pulumi/pull/22379)

- [pcl] Apply default values from resource schemas
  [#22393](https://github.com/pulumi/pulumi/pull/22393)

- [sdk/{bun,go,nodejs,python}] Wire Cancel RPC to language host Run
  [#22397](https://github.com/pulumi/pulumi/pull/22397)

- [sdk/nodejs] Allow TypeScript 6 as a peer dependency
  [#22340](https://github.com/pulumi/pulumi/pull/22340)

- [sdk/nodejs] Fix closure serialization for __importStar-wrapped modules
  [#22388](https://github.com/pulumi/pulumi/pull/22388)

- [sdk/python] Cache type metadata and class references in Python SDK to reduce CPU overhead during serialization
  [#22422](https://github.com/pulumi/pulumi/pull/22422)

- [sdk/python] Replace busy-wait polling in wait_for_rpcs with asyncio.wait
  [#22411](https://github.com/pulumi/pulumi/pull/22411)


### Miscellaneous

- [cli] Add update metadata to the otel root span
  [#22357](https://github.com/pulumi/pulumi/pull/22357)

- [java] Update to v1.22.0
  [#22437](https://github.com/pulumi/pulumi/pull/22437)

- [sdk/nodejs] Use nodenext for moduleResolution and module
  [#22363](https://github.com/pulumi/pulumi/pull/22363)

## 3.228.0 (2026-03-25)


### Features

- [cli] Don't apply the secrets filter to `true` and `false` (case-insensitive)
  [#22269](https://github.com/pulumi/pulumi/pull/22269)

- [cli] Add grpcs:// support and header authentication to OTLP exporter
  [#22320](https://github.com/pulumi/pulumi/pull/22320)

- [cli] Read OTEL_RESOURCE_ATTRIBUTES
  [#22329](https://github.com/pulumi/pulumi/pull/22329)

- [auto/nodejs] Add low-level "cancel" command to the auto-generated interface
  [#22156](https://github.com/pulumi/pulumi/pull/22156)

- [cli/state] Allow `pulumi state delete` to accept multiple resource URNs and delete them in a dependency-safe order


### Bug Fixes

- [cli] Allow relative file paths for --otel-traces
  [#22300](https://github.com/pulumi/pulumi/pull/22300)

- [cli] Bridge opentracing spans from providers into OTel
  [#22313](https://github.com/pulumi/pulumi/pull/22313)

- [cli] Correctly end spans for GRPC streams
  [#22304](https://github.com/pulumi/pulumi/pull/22304)

- [cli/about] Do not include the access token in plain text
  [#22347](https://github.com/pulumi/pulumi/pull/22347)

- [display] Fix detailed diff indentation so changed resources are not visually nested under unrelated visible resources when unchanged parents are hidden.
  [#22317](https://github.com/pulumi/pulumi/pull/22317)

- [cli/import] Fix import codegen when generating references to non-standard names
  [#22319](https://github.com/pulumi/pulumi/pull/22319)

- [engine] Update golang version
  [#22277](https://github.com/pulumi/pulumi/pull/22277)

- [pcl] Typecheck component inputs in PCL programs
  [#22292](https://github.com/pulumi/pulumi/pull/22292)

- [programgen/{nodejs,python}] Fix literal conversion when calling into local components
  [#22306](https://github.com/pulumi/pulumi/pull/22306)


### Miscellaneous

- [cli] Add CLI metadata to the root span
  [#22305](https://github.com/pulumi/pulumi/pull/22305)

- [cli] Add more OTel interceptors for GRPC clients
  [#22309](https://github.com/pulumi/pulumi/pull/22309)

- [cli] Add spans for plugin installation and add more attributes for dependency installation
  [#22303](https://github.com/pulumi/pulumi/pull/22303)

- [cli] Allow setting a GRPC endpoint for performance tests
  [#22330](https://github.com/pulumi/pulumi/pull/22330)

- [backend/diy] Start deprecation of non-project mode for DIY backends
  [#19625](https://github.com/pulumi/pulumi/pull/19625)

## 3.227.0 (2026-03-19)


### Features

- [engine] The engine will fill in Name and Type for ResourceReference values on the wire protocol
  [#22208](https://github.com/pulumi/pulumi/pull/22208)

- [sdk/bun] Add support for running policy packs with bun
  [#22206](https://github.com/pulumi/pulumi/pull/22206)

- [cli/policy] Auto-install missing policy analyzer plugins
  [#22196](https://github.com/pulumi/pulumi/pull/22196)

- [sdk/python] Add lock file detection for picking the Python toolchain
  [#22234](https://github.com/pulumi/pulumi/pull/22234)


### Bug Fixes

- [cli] Use distinct exit codes for different types of error
  [#22205](https://github.com/pulumi/pulumi/pull/22205)

- [cli] Improve SAML SSO reauthorization error message

- [engine] Fix snapshot integrity error in refresh v2 with changed parents
  [#22190](https://github.com/pulumi/pulumi/pull/22190)

- [pcl] Continue running after errors when running with --continue-on-error
  [#22171](https://github.com/pulumi/pulumi/pull/22171)

- [pcl] Deprecate labels on package blocks
  [#22253](https://github.com/pulumi/pulumi/pull/22253)

- [programgen] Preserve traversal parts in rewriteRelativeTraversalExpression
  [#22249](https://github.com/pulumi/pulumi/pull/22249)

- [sdk/bun] Check for an SDK version compatible with bun
  [#22262](https://github.com/pulumi/pulumi/pull/22262)

- [programgen/nodejs] Correctly generate `for` expressions
  [#22219](https://github.com/pulumi/pulumi/pull/22219)

- [sdk/go] Add support for Azure DevOps git URLs in pulumi package publish code paths
  [#22217](https://github.com/pulumi/pulumi/pull/22217)

- [programgen/python] Correctly generate list & dictionary comprehension in Python code
  [#22182](https://github.com/pulumi/pulumi/pull/22182)


### Miscellaneous

- [backend] Move CloudConsoleURL from httpstate to httpstate/client
  [#22258](https://github.com/pulumi/pulumi/pull/22258)

- [docs] Move remaining content from /developer-docs to /docs
  [#22225](https://github.com/pulumi/pulumi/pull/22225)

- [sdk/bun] Add a test for the function serialization error message when using bun
  [#22207](https://github.com/pulumi/pulumi/pull/22207)

- [sdk/bun] Run policy language tests for bun
  [#22209](https://github.com/pulumi/pulumi/pull/22209)

- [sdk/bun] Mark pulumi-language-bun as a bundled plugin
  [#22265](https://github.com/pulumi/pulumi/pull/22265)

- [sdk/{bun,nodejs}] Use defaultErrorMessage in run-plugin and run-policy-pack
  [#22210](https://github.com/pulumi/pulumi/pull/22210)

## 3.226.0 (2026-03-11)


### Features

- [backend/service] Automatically repair snapshot integrity issues, while sending an error event to the backend for further diagnosis
  [#22179](https://github.com/pulumi/pulumi/pull/22179)

- [cli] Add a --otel-traces flag, that allows writing otel traces to a file, or directly to a grpc interface
  [#22129](https://github.com/pulumi/pulumi/pull/22129)

- [engine] Engine will use provider references from `__self__` arguments to calls
  [#22114](https://github.com/pulumi/pulumi/pull/22114)

- [sdk/bun] Support bun as a runtime
  [#22177](https://github.com/pulumi/pulumi/pull/22177)
  [#22049](https://github.com/pulumi/pulumi/pull/22049)

- [sdk/bun] Add debugger support for the bun runtime
  [#22177](https://github.com/pulumi/pulumi/pull/22177)

- [sdk/bun] Add support for Bun as a plugin runtime
  [#22189](https://github.com/pulumi/pulumi/pull/22189)


### Bug Fixes

- [engine] Fix ReplacementTrigger firing due to dependency changes
  [#22119](https://github.com/pulumi/pulumi/pull/22119)

- [engine] Correctly serialize output values to the snapshot rather than always recording them as computed even when known
  [#22120](https://github.com/pulumi/pulumi/pull/22120)

- [pcl] Support resource ranges in PCL
  [#22144](https://github.com/pulumi/pulumi/pull/22144)

- [cli/config] Include environments used when refreshing a stack's config
  [#22103](https://github.com/pulumi/pulumi/pull/22103)

- [cli/display] Fix `pulumi destroy` not showing parent resource hierarchy
  [#22148](https://github.com/pulumi/pulumi/pull/22148)

- [cli/package] Correctly parse package URLs with .git in them
  [#22174](https://github.com/pulumi/pulumi/pull/22174)

- [cli/plugin] Fix package get-schema for binary providers at relative paths
  [#22107](https://github.com/pulumi/pulumi/pull/22107)

- [sdk/python] Handle null detailedDiff in automation StepEventMetadata JSON parsing
  [#22140](https://github.com/pulumi/pulumi/pull/22140)

- [cli/state] Fix state move integrity errors when copied providers depend on resources left in source stack
  [#22141](https://github.com/pulumi/pulumi/pull/22141)


### Miscellaneous

- [cli/about] Show bun information in `pulumi about`
  [#22121](https://github.com/pulumi/pulumi/pull/22121)

- [programgen/go] Target go 1.25 for generated go.mod files (instead of go 1.23)
  [#22070](https://github.com/pulumi/pulumi/pull/22070)

- [sdkgen/go] Target go 1.25 for generated go.mod files for SDKs (instead of go 1.20)
  [#22131](https://github.com/pulumi/pulumi/pull/22131)

- [sdk/python] Read Poetry and uv lockfiles to determine program dependencies
  [#22072](https://github.com/pulumi/pulumi/pull/22072)

- [sdk/python] Use importlib to find pulumi-plugin.json for installed packages
  [#22127](https://github.com/pulumi/pulumi/pull/22127)

## 3.225.1 (2026-03-05)


### Bug Fixes

- [sdk/go] Add per-context packageRef caching for parameterized providers to fix concurrent inline programs

- [engine] Fix inheritence of default providers across resources of different packages
  [#22101](https://github.com/pulumi/pulumi/pull/22101)

- [programgen/go] Fix panic on digit-prefixed schema properties in Go code generation
  [#21917](https://github.com/pulumi/pulumi/pull/21917)

- [programgen/go] Fix plain values not always being lifted to input/output values when needed
  [#22084](https://github.com/pulumi/pulumi/pull/22084)

- [programgen/python] Fix generation of `entries` and `lookup` calls
  [#22086](https://github.com/pulumi/pulumi/pull/22086)

## 3.225.0 (2026-03-04)


### Features

- [engine] Automatically make invoke outputs secret when there is a secret input, and the invoke provider does not support secrets
  [#21959](https://github.com/pulumi/pulumi/pull/21959)

- [engine] The engine now handles the inheritance of the `provider` option in resource registrations
  [#21999](https://github.com/pulumi/pulumi/pull/21999)

- [engine] Enable journaling by default. It can still be turned off using the PULUMI_DISABLE_JOURNALING env variable
  [#22041](https://github.com/pulumi/pulumi/pull/22041)

- [programgen] PCL can now express config values should be read as secrets
  [#22066](https://github.com/pulumi/pulumi/pull/22066)

- [yaml] Update yaml to v1.30.0

- [cli/engine] Add a flag for automatically opening a Neo task on preview/up failure
  [#21960](https://github.com/pulumi/pulumi/pull/21960)

- [cli/package] Support source-based packages in `pulumi schema check`, not just schema files
  [#21897](https://github.com/pulumi/pulumi/pull/21897)


### Bug Fixes

- [cli] Fix `stack import` panicking when importing a service stack into a DIY backend
  [#22076](https://github.com/pulumi/pulumi/pull/22076)

- [engine] Fix panic when a new component resource in the program is not targeted
  [#21957](https://github.com/pulumi/pulumi/pull/21957)

- [sdk/nodejs] Implement GetProgramDependencies for bun and pnpm
  [#22065](https://github.com/pulumi/pulumi/pull/22065)


### Miscellaneous

- [cli] Build language plugins with the grpcnotrace tag to reduce the binary size
  [#22012](https://github.com/pulumi/pulumi/pull/22012)

## 3.224.0 (2026-02-26)


### Features

- [backend/diy] Add zstd compression option for DIY backend state files
  [#21877](https://github.com/pulumi/pulumi/pull/21877)


### Bug Fixes

- [cli/state] `state move` now correctly handles reparenting of resources

- [pkg] Correct the schema for "pulumi:pulumi:StackReference"
  [#21895](https://github.com/pulumi/pulumi/pull/21895)

- [programgen/nodejs] Correct the semantics of singleOrNone in generated files
  [#21947](https://github.com/pulumi/pulumi/pull/21947)

- [sdk/python] Fix `StepEventMetadata.from_json` reading `detailed_diff` (snake_case) instead of `detailedDiff` (camelCase), and `PolicyEvent.from_json` reading `resource_urn` instead of `resourceUrn`, causing both fields to always be `None`
  [#21714](https://github.com/pulumi/pulumi/pull/21714)

- [sdk/python] Convert integer component inputs to `int`
  [#21944](https://github.com/pulumi/pulumi/pull/21944)

- [sdk/python] Fix crash in forked processes using automation API
  [#21937](https://github.com/pulumi/pulumi/pull/21937)


### Miscellaneous

- [sdk] Update java, dotnet & yaml
  [#21961](https://github.com/pulumi/pulumi/pull/21961)

- [sdk/python] Improve the performance of `contains_unknowns` for large objects
  [#21893](https://github.com/pulumi/pulumi/pull/21893)

## 3.223.0 (2026-02-19)


### Bug Fixes

- [engine] Report policy pack installation errors
  [#21882](https://github.com/pulumi/pulumi/pull/21882)

## 3.222.0 (2026-02-18)


### Features

- [programgen/go] Generate Call requests
  [#21836](https://github.com/pulumi/pulumi/pull/21836)


### Bug Fixes

- [sdk/{nodejs,python}] Fix hang when loading policy packs that use v1.18.1 or older of the policy SDK
  [#21866](https://github.com/pulumi/pulumi/pull/21866)

## 3.221.0 (2026-02-17)


### Features

- [auto] Support Go 1.26
  [#21835](https://github.com/pulumi/pulumi/pull/21835)

- [engine] BREAKING: Rename `pulumiVersionRange` to `requiredPulumiVersion` in `PulumiPlugin.yaml`
  [#21807](https://github.com/pulumi/pulumi/pull/21807)

- [cli/plugin] Reduce GitHub API usage when downloading plugins
  [#21774](https://github.com/pulumi/pulumi/pull/21774)

- [protobuf] Add loader_target to RunPluginRequest
  [#21763](https://github.com/pulumi/pulumi/pull/21763)

- [sdk/nodejs] Support enums when inferring schemas from components
  [#21787](https://github.com/pulumi/pulumi/pull/21787)

- [sdk/nodejs] Support the Partial<T> utility type in component schema inference
  [#21802](https://github.com/pulumi/pulumi/pull/21802)

- [sdk/nodejs] Support the Required<T> utility type in component schema inference
  [#21803](https://github.com/pulumi/pulumi/pull/21803)


### Bug Fixes

- [cli] Make stack graph output deterministic
  [#21786](https://github.com/pulumi/pulumi/pull/21786)

- [engine] Fix snapshot integrity error in `refresh --run-program` with component resources
  [#21806](https://github.com/pulumi/pulumi/pull/21806)

- [engine] Fix race in refresh --run-program
  [#21815](https://github.com/pulumi/pulumi/pull/21815)

- [programgen/go] Correctly handle import paths for nested modules
  [#21812](https://github.com/pulumi/pulumi/pull/21812)

- [sdkgen] Support type references to parameterized and third-party packages
  [#21804](https://github.com/pulumi/pulumi/pull/21804)

- [sdkgen/go] Do not depend on pulumix against instructions for enums
  [#21818](https://github.com/pulumi/pulumi/pull/21818)

- [cli/{install,package}] Don't panic when a non-absolute path is passed to `pulumi package get-schema` where the PulumiPlugin.yaml has a packages section
  [#21794](https://github.com/pulumi/pulumi/pull/21794)

- [cli/{install,package}] Only link a Pulumi project once
  [#21788](https://github.com/pulumi/pulumi/pull/21788)

- [cli/{install,package}] Run in the correct location when using `uv` to link python packages
  [#21796](https://github.com/pulumi/pulumi/pull/21796)

- [cli/package] Allow underscores in the path of plugin URLs
  [#21778](https://github.com/pulumi/pulumi/pull/21778)

- [sdk/{nodejs,python}] Use new policy plugin support to run policy packs
  [#21684](https://github.com/pulumi/pulumi/pull/21684)

- [sdk/python] Surface errors from uv, poetry or pip during linking
  [#21770](https://github.com/pulumi/pulumi/pull/21770)

- [sdk/python] Always surface errors from uv, poetry or pip during dependency installation
  [#21814](https://github.com/pulumi/pulumi/pull/21814)

- [sdkgen/python] Add missing blank line before :param lists
  [#21789](https://github.com/pulumi/pulumi/pull/21789)

## 3.220.0 (2026-02-10)


### Features

- [cli] Show environment variables that were set if a snapshot integrity error happens
  [#21709](https://github.com/pulumi/pulumi/pull/21709)

- [cli/{install,package}] Use the Pulumi Cloud Registry by default to resolve package names

- [engine] Pass replacement trigger through to Construct
  [#21408](https://github.com/pulumi/pulumi/pull/21408)

- [engine] Add EnvVarMappings resource option for provider resources, allowing environment variables to be remapped before being passed to the provider
  [#21572](https://github.com/pulumi/pulumi/pull/21572)

- [pkg] BREAKING: Deprecate github.com/pulumi/pulumi/pkg/v3/codegen/dotnet in favor of github.com/pulumi/pulumi-dotnet/pulumi-language-dotnet/v3/codegen. This package will be removed from pulumi/pulumi soon!
  [#21720](https://github.com/pulumi/pulumi/pull/21720)


### Bug Fixes

- [cli] Retry `yarn install` when it fails (e.g. during `pulumi install`)
  [#21707](https://github.com/pulumi/pulumi/pull/21707)

- [engine] Deal with errors in elided journal entries correctly
  [#21576](https://github.com/pulumi/pulumi/pull/21576)

- [sdk/nodejs] Fix remote components with PULUMI_NODEJS_SKIP_COMPONENT_INPUTS

- [sdk/python] Fix `_LazyModule` to not trigger full module load for introspection attributes
  [#21620](https://github.com/pulumi/pulumi/pull/21620)

- [sdkgen/python] Remove workaround for slow typechecking with MyPy and PyCharm
  [#21722](https://github.com/pulumi/pulumi/pull/21722)


### Miscellaneous

- [cli] Write logfile location if verbosity is >= 1 to stderr instead of stdout
  [#21663](https://github.com/pulumi/pulumi/pull/21663)

## 3.219.0 (2026-02-05)


### Features

- [cli] Allow setting `requiredPulumiVersion` in Pulumi.yaml
  [#21627](https://github.com/pulumi/pulumi/pull/21627)

- [cli/{install,package}] Allow using private packages as local dependencies in components
  [#21664](https://github.com/pulumi/pulumi/pull/21664)

- [cli/policy] Add `pulumi policy install` command
  [#21652](https://github.com/pulumi/pulumi/pull/21652)

- [engine] Run analyzer calls in parallel
  [#21631](https://github.com/pulumi/pulumi/pull/21631)

- [programgen/dotnet] Codegen RequirePulumiVersion for Dotnet
  [#21621](https://github.com/pulumi/pulumi/pull/21621)

- [sdk/python] Add support for the `OnError` resource hook
  [#21644](https://github.com/pulumi/pulumi/pull/21644)

- [sdk/python] Add support for protobuf 6
  [#21647](https://github.com/pulumi/pulumi/pull/21647)


### Bug Fixes

- [cli] Allow positional arguments to be passed to `convert` again
  [#21604](https://github.com/pulumi/pulumi/pull/21604)
  [#21614](https://github.com/pulumi/pulumi/pull/21614)

- [engine] Download/install required policy packs in parallel with plugins
  [#21651](https://github.com/pulumi/pulumi/pull/21651)

- [cli/package] Correctly install packages that depend on other packages for `pulumi package add` and `pulumi package get-schema`.
  [#21321](https://github.com/pulumi/pulumi/pull/21321)

- [programgen/python] Fix panic when ranging over a resource output that is an array of objects
  [#21679](https://github.com/pulumi/pulumi/pull/21679)

- [sdk/python] Fix issue with generic subclasses of `dynamic.Resource`
  [#21670](https://github.com/pulumi/pulumi/pull/21670)


### Miscellaneous

- [sdk/python] Relax pip version constraint
  [#21639](https://github.com/pulumi/pulumi/pull/21639)

## 3.218.0 (2026-01-29)


### Features

- [sdk/nodejs] Add support for the `OnError` resource hook


### Bug Fixes

- [cli] Allow positional arguments to be passed to `convert` again

- [cli/install] Correctly include git forge organizations as schema namespaces when generating SDKs
  [#21579](https://github.com/pulumi/pulumi/pull/21579)

- [cli/{install,package}] Correctly grab package names for Python & NodeJS
  [#21577](https://github.com/pulumi/pulumi/pull/21577)

## 3.217.1 (2026-01-27)


### Features

- [sdk/go] Add support for the `OnError` resource hook
  [#21515](https://github.com/pulumi/pulumi/pull/21515)


### Bug Fixes

- [cli/install] Copy files when linking to be robust to copying across file partitions
  [#21549](https://github.com/pulumi/pulumi/pull/21549)

- [cli/install] Do not double install plugins with explicit parameterizations
  [#21548](https://github.com/pulumi/pulumi/pull/21548)

- [cli/install] Copy files when linking instead of renaming
   [#21549](https://github.com/pulumi/pulumi/pull/21549)


**Full Changelog**: https://github.com/pulumi/pulumi/compare/v3.217.0...v3.217.1

## 3.217.0 (2026-01-23)


### Features

- [cli] Extract organization, team, and user from OIDC JWT claims during login
  [#21462](https://github.com/pulumi/pulumi/pull/21462)

- [engine] Add the `OnError` resource hook to allow for custom retry policies
  [#21291](https://github.com/pulumi/pulumi/pull/21291)

- [cli/engine] Add --plan up flag
  [#21368](https://github.com/pulumi/pulumi/pull/21368)

- [sdk/nodejs] Add requirePulumiVersion to the Node.js SDK
  [#21528](https://github.com/pulumi/pulumi/pull/21528)
  [#21478](https://github.com/pulumi/pulumi/pull/21478)

- [sdk/python] Add require_pulumi_version to the Python SDK
  [#21528](https://github.com/pulumi/pulumi/pull/21528)
  [#21430](https://github.com/pulumi/pulumi/pull/21430)

- [sdk/go] Add CheckPulumiVersion to the Go SDK
  [#21528](https://github.com/pulumi/pulumi/pull/21528)
  [#21514](https://github.com/pulumi/pulumi/pull/21514)

### Bug Fixes

- [auto/python] Implement `About` in Python automation API server
  [#21479](https://github.com/pulumi/pulumi/pull/21479)

- [engine] When importing a state file that refers to the service backed secret manager, make `stack import` reconfigure it for the target stack if required
  [#20966](https://github.com/pulumi/pulumi/pull/20966)

- [protobuf] Fix alias options being passed to Construct for remote components
  [#21050](https://github.com/pulumi/pulumi/pull/21050)

- [sdk/nodejs] Fix issue with serialized async generators
  [#21484](https://github.com/pulumi/pulumi/pull/21484)

## 3.216.0 (2026-01-16)


### Features

- [build] Don't set PULUMI_ROOT with mise
  [#21457](https://github.com/pulumi/pulumi/pull/21457)

- [cli] Default to Pulumi Cloud when using an OIDC token for login
  [#21322](https://github.com/pulumi/pulumi/pull/21322)

- [engine] Add CheckPulumiVersion RPC to the engine
  [#21429](https://github.com/pulumi/pulumi/pull/21429)

- [protobuf] Remove ProviderHandshakeResponse.pulumi_version_range
  [#21438](https://github.com/pulumi/pulumi/pull/21438)

- [sdk/nodejs] Allow dynamic providers to return inputs from read() for accurate diffs after refresh
  [#21315](https://github.com/pulumi/pulumi/pull/21315)

- [sdk/nodejs] Add support for serializing async generators
  [#21410](https://github.com/pulumi/pulumi/pull/21410)

- [sdk/python] Allow dynamic providers to return inputs from read() for accurate diffs after refresh
  [#21315](https://github.com/pulumi/pulumi/pull/21315)


### Bug Fixes

- [engine] Optimize StackReference performance
  [#21446](https://github.com/pulumi/pulumi/pull/21446)

- [cli/display] Fix message renderer on windows
  [#21401](https://github.com/pulumi/pulumi/pull/21401)

- [sdk/nodejs] Fix RangeError in defaultErrorMessage when error objects are large
  [#21409](https://github.com/pulumi/pulumi/pull/21409)


### Miscellaneous

- [sdk/dotnet] Update dotnet to v3.97.0

## 3.215.0 (2026-01-07)


### Features

- [cli/plugin] Allow plugins to specify a supported version range for the CLI
  [#21335](https://github.com/pulumi/pulumi/pull/21335)


### Bug Fixes

- [cli] Filter internal properties like __defaults from diff display
  [#21359](https://github.com/pulumi/pulumi/pull/21359)

- [cli/config] Make `config set --type bool` accept different spellings of boolean values instead of only lowercase "true"
  [#21314](https://github.com/pulumi/pulumi/pull/21314)

- [sdk/python] Fix import_resources with converter failing due to --stack argument placement
  [#21373](https://github.com/pulumi/pulumi/pull/21373)


### Miscellaneous

- [cli] Update pulumi-dotnet to 3.96.1

- [cli/package] Remove superfluous version string
  [#21351](https://github.com/pulumi/pulumi/pull/21351)

## 3.214.1 (2026-01-03)


### Bug Fixes

- [cli/package] Preserve existing behavior when `pulumi package add` is used with a local provider
  [#21350](https://github.com/pulumi/pulumi/pull/21350)

- [pkg] Create namespace aliases to avoid Pulumi namespace collisions during codegen
  [#21325](https://github.com/pulumi/pulumi/pull/21325)

## 3.214.0 (2025-12-30)


### Features

- [cli] Add --config and --config-path options to destroy and refresh
  [#21299](https://github.com/pulumi/pulumi/pull/21299)

- [sdkgen] Add `OutputStyleOnly` flag to functions to not emit their plain variants
  [#21198](https://github.com/pulumi/pulumi/pull/21198)

- [sdk/python] Add support for `replacement_trigger` in the Python SDK
  [#20940](https://github.com/pulumi/pulumi/pull/20940)


### Bug Fixes

- [engine] Pass ignoreChanges when issuing no-diff updates that resolve initErrors
  [#21319](https://github.com/pulumi/pulumi/pull/21319)

- [programgen] Fix a bug in programgen binding to invokes from parameterized packages
  [#21284](https://github.com/pulumi/pulumi/pull/21284)

- [cli/plugin] Fix plugin download URL overrides for fallback mechanism
  [#21095](https://github.com/pulumi/pulumi/pull/21095)


### Miscellaneous

- [pkg] Upgrade pulumi-java to 1.20.0

## 3.213.0 (2025-12-17)


### Bug Fixes

- [sdkgen/go] Generate three-level nested builtin output types for Go SDK
  [#21248](https://github.com/pulumi/pulumi/pull/21248)


### Miscellaneous

- [pkg] Move plugin downloading from pkg into sdk
  [#21220](https://github.com/pulumi/pulumi/pull/21220)

## 3.212.0 (2025-12-12)


### Bug Fixes

- [yaml] Update pulumi-yaml to v1.26.1

## 3.211.0 (2025-12-11)


### Features

- [cli/about] Print Node.js package manager information in `pulumi about`
  [#21163](https://github.com/pulumi/pulumi/pull/21163)

- [backend/diy] Add stack tags support for DIY backends (S3, Postgres, file-based, etc.).

DIY backends now support stack tags functionality, bringing feature parity with cloud backends.
This includes:

- Full CRUD operations for stack tags (create, read, update, delete)
- Automatic system tag injection (e.g., `pulumi:project`)
- Tag filtering support in stack listing operations
- Backward compatibility with existing stacks (no tags file required)
- Atomic operations with caching for performance
- Automatic cleanup of tag files when stacks are deleted

Tags are stored as separate `.pulumi-tags` files alongside stack checkpoints, using a versioned
JSON format. The implementation works across all DIY backend storage types including S3, Azure Blob,
Google Cloud Storage, PostgreSQL, and local file systems.

Example usage:
```bash
pulumi stack tag set environment production
pulumi stack tag set owner backend-team
pulumi stack ls --tag-filter environment=production
```
  [#19882](https://github.com/pulumi/pulumi/pull/19882)

- [backend/service] Improve startup performance with the service as backend
  [#21176](https://github.com/pulumi/pulumi/pull/21176)

- [sdk/nodejs] Add support for `replacement_trigger` in the NodeJS SDK
  [#20939](https://github.com/pulumi/pulumi/pull/20939)

- [sdk/python] Allow setting version for python component providers
  [#21149](https://github.com/pulumi/pulumi/pull/21149)


### Bug Fixes

- [cli/package] Correctly identify the innermost Project/Plugin when running `pulumi package add`
  [#21137](https://github.com/pulumi/pulumi/pull/21137)

- [engine] Allow referencing multiple git/github/gitlab components from the same repo
  [#21119](https://github.com/pulumi/pulumi/pull/21119)

- [programgen/go] Account for name conflicts in resource creation functions
  [#21107](https://github.com/pulumi/pulumi/pull/21107)

- [sdk/python] Fix cancellation handling in a few places in the python language host
  [#21145](https://github.com/pulumi/pulumi/pull/21145)

- [sdkgen/go] Fix generation of lifted single-value calls in parameterized SDKs
  [#21115](https://github.com/pulumi/pulumi/pull/21115)


### Miscellaneous

- [cli] Don't attempt to re-install plugin dependencies on load failure for plugins based on git with a nested path
  [#21148](https://github.com/pulumi/pulumi/pull/21148)

- [sdk/{dotnet,java,yaml}] Bump language runtimes for dotnet, java, and yaml
  [#21201](https://github.com/pulumi/pulumi/pull/21201)

- [cli/engine] Add language runtime metadata to update metadata
  [#21186](https://github.com/pulumi/pulumi/pull/21186)

## 3.210.0 (2025-12-03)


### Features

- [cli/about] Print python toolchain information in `pulumi about`

- [sdk/java] Update java to v1.18

- [components/nodejs] Local components will use the version from package.json rather than 0.0.0
  [#21100](https://github.com/pulumi/pulumi/pull/21100)

- [cli/package] Add `pulumi package delete` command to delete package versions from the Pulumi Registry
  [#21069](https://github.com/pulumi/pulumi/pull/21069)

- [cli/package] Always print the schema first in `package get-schema`, then print any binding errors
  [#21080](https://github.com/pulumi/pulumi/pull/21080)

- [sdk/python] Require `grpcio>=1.75.1` on Python 3.14
  [#21113](https://github.com/pulumi/pulumi/pull/21113)


### Bug Fixes

- [sdk/nodejs] Fix ComponentResources transfering input arguments to output properties automatically
  [#21094](https://github.com/pulumi/pulumi/pull/21094)


### Miscellaneous

- [sdk/nodejs] Remove @types/uuid type declarations dev dependency
  [#21077](https://github.com/pulumi/pulumi/pull/21077)

## 3.209.0 (2025-11-26)


### Features

- [cli] Add native support for OIDC token exchange when logging into Pulumi Cloud. Run `pulumi login --help` for more information.
  [#20974](https://github.com/pulumi/pulumi/pull/20974)

- [sdk/python] Allow older grpcio and protobuf dependencies
  [#21007](https://github.com/pulumi/pulumi/pull/21007)

- [sdkgen/{dotnet,go,nodejs,python}] Generate .gitignore and .gitattributes files for generated SDKs
  [#21034](https://github.com/pulumi/pulumi/pull/21034)


### Bug Fixes

- [cli/install] Correctly install non-standard plugins. See https://github.com/pulumi/pulumi/issues/20953 for more information
  [#20983](https://github.com/pulumi/pulumi/pull/20983)

- [cli/new] Create pyproject.toml for uv and poetry projects when using --generate-only
  [#20979](https://github.com/pulumi/pulumi/pull/20979)

- [sdk/nodejs] Fix serialization errors due to SxS copies of the SDK
  [#21029](https://github.com/pulumi/pulumi/pull/21029)

- [sdk/python] Add `PropertyValue` runtime validation checks
  [#21058](https://github.com/pulumi/pulumi/pull/21058)


### Miscellaneous

- [engine] Don't send root directory and runtime options to language plugins as command line arguments
  [#21054](https://github.com/pulumi/pulumi/pull/21054)

- [sdk/{dotnet,java,yaml}] Bump language runtimes for yaml, dotnet and java

## 3.208.0 (2025-11-20)


### Features

- [cli] Expose all command flags as env vars (e.g. --refresh can now be set with PULUMI_OPTION_REFRESH)
  [#20868](https://github.com/pulumi/pulumi/pull/20868)

- [cli/install] Make `pulumi install` recurse into local packages
  [#20945](https://github.com/pulumi/pulumi/pull/20945)

- [engine] Add a `replacement_trigger` resource option. Any change to this value between program runs will trigger a replace of the resource
  [#20936](https://github.com/pulumi/pulumi/pull/20936)

- [engine] Add a new builtin `Stash` resource which can be used to save a value to state
  [#20819](https://github.com/pulumi/pulumi/pull/20819)

- [protobuf] Add `Language.Template` RPC to protos
  [#20948](https://github.com/pulumi/pulumi/pull/20948)

- [sdk/go] Add support for `replacement_trigger` in the Go SDK
  [#20937](https://github.com/pulumi/pulumi/pull/20937)


### Bug Fixes

- [engine] Fix duplicate resource snapshot integrity issue with aliases
  [#20926](https://github.com/pulumi/pulumi/pull/20926)

- [engine] Allow resources marked as `Delete` to be targeted, and take them into account for dependency calculation
  [#20962](https://github.com/pulumi/pulumi/pull/20962)

- [engine] Fix a panic when previewing and import of a resource that wants to delete and then replace due to diffs
  [#20997](https://github.com/pulumi/pulumi/pull/20997)

- [pkg] Include invalid property names in bind errors
  [#20989](https://github.com/pulumi/pulumi/pull/20989)

- [sdk/python] Don’t raise when looking up a stack reference output that does not exist
  [#20938](https://github.com/pulumi/pulumi/pull/20938)

- [sdkgen/python] Ensure resource args accept typeddicts when no language info is specified
  [#20982](https://github.com/pulumi/pulumi/pull/20982)


### Miscellaneous

- [cli] Document the [template|url] argument in `pulumi up` command help text
  [#20996](https://github.com/pulumi/pulumi/pull/20996)

## 3.207.0 (2025-11-12)


### Features

- [cli] Log gRPC requests before invoking them in gRPC debug interceptor
  [#20817](https://github.com/pulumi/pulumi/pull/20817)

- [engine] Add `ReplaceWith` resource option to allow one resource's replace operations to trigger another's
  [#20693](https://github.com/pulumi/pulumi/pull/20693)

- [sdkgen/python] Allow all PEP440 version specifiers to be used


### Bug Fixes

- [cli/import] Return errors when an import fails
  [#20904](https://github.com/pulumi/pulumi/pull/20904)

- [engine] Fix parenting of resources in some cases in `refresh --run-program`
  [#20894](https://github.com/pulumi/pulumi/pull/20894)

- [engine] Fix StackReference secrets performance
  [#20908](https://github.com/pulumi/pulumi/pull/20908)

- [programgen] Do not panic when re-writing type-invalid PCL
  [#20770](https://github.com/pulumi/pulumi/pull/20770)

- [sdk/go] Fix import path in instructions when linking a package in Go
  [#20888](https://github.com/pulumi/pulumi/pull/20888)

- [sdk/nodejs] Fix closure serialization on Node.js v25.2.0
  [#20913](https://github.com/pulumi/pulumi/pull/20913)

- [sdk/{nodejs,python}] Avoid cancellations due to do slow processing of requests

- [sdk/python] Avoid cancellations due to do slow processing of requests in the callbacks server
  [#20917](https://github.com/pulumi/pulumi/pull/20917)


### Miscellaneous

- [engine] Stop sending ConfigPropertyMap as part of RunRequest
  [#20887](https://github.com/pulumi/pulumi/pull/20887)

## 3.206.0 (2025-11-05)


### Features

- [protobuf] Pass a `preview` flag to invokes so they can tell if they're being called during a preview
  [#20827](https://github.com/pulumi/pulumi/pull/20827)

- [cli/about] Include PULUMI_* environment variables in the `pulumi about` output
  [#20855](https://github.com/pulumi/pulumi/pull/20855)

- [auto/go] Get event log over gRPC instead of trying to read it from a text file
  [#20822](https://github.com/pulumi/pulumi/pull/20822)

- [auto/nodejs] Get event log over gRPC instead of trying to read it from a text file
  [#20824](https://github.com/pulumi/pulumi/pull/20824)

- [auto/python] Get event log over gRPC instead of trying to read it from a text file
  [#20833](https://github.com/pulumi/pulumi/pull/20833)

- [cli/engine] Add environment variable to add --refresh to preview,update,destroy
  [#20797](https://github.com/pulumi/pulumi/pull/20797)

- [sdk/nodejs] Add PULUMI_NODEJS_SKIP_COMPONENT_INPUTS environment variable to skip the new feature of sending component inputs to the engine for diffing and state storage
  [#20842](https://github.com/pulumi/pulumi/pull/20842)


### Bug Fixes

- [engine] Fix duplicate resource snapshot integrity issue, when running `pulumi up --refresh --run-program` and when a resource `PendingReplacement` exists in the snapshot
  [#20812](https://github.com/pulumi/pulumi/pull/20812)

- [engine] Support floating point NaN and Inf values in resource state
  [#20843](https://github.com/pulumi/pulumi/pull/20843)


### Miscellaneous

- [sdk/go] Use Language.Link to link Go packages
  [#20811](https://github.com/pulumi/pulumi/pull/20811)

## 3.205.0 (2025-10-28)


### Bug Fixes

- [cli/display] Improve how the severity is displayed for policy violations
  [#20805](https://github.com/pulumi/pulumi/pull/20805)

- [engine] Fix an issue where `refresh --run-program` could potentially run forever
  [#20781](https://github.com/pulumi/pulumi/pull/20781)

## 3.204.0 (2025-10-23)


### Features

- [cli] Print replace diffs when a resource tries to replace but is blocked by still having an import id set
  [#20762](https://github.com/pulumi/pulumi/pull/20762)

- [engine] Support overriding policy severity on violations
  [#20767](https://github.com/pulumi/pulumi/pull/20767)

- [backend/service] Send journal entries to the backend if it's supported
  [#20343](https://github.com/pulumi/pulumi/pull/20343)


### Bug Fixes

- [engine] Fix a potential snapshot integrity error when a resources dependency fails to be destroyed using `destroy --run-program`
  [#20692](https://github.com/pulumi/pulumi/pull/20692)

- [engine] Fix import error to contain the import ID of non-existent resources
  [#20753](https://github.com/pulumi/pulumi/pull/20753)

- [sdk/nodejs] Pass secret values as Output objects to resource hooks to properly maintain their secretness. Previously hooks received an internal representation for secret values.
  [#20774](https://github.com/pulumi/pulumi/pull/20774)

- [sdk/python] Pass secret values as Output objects to resource hooks to properly maintain their secretness. Previously hooks received an internal representation for secret values.
  [#20769](https://github.com/pulumi/pulumi/pull/20769)

- [sdkgen/go] Fix codegen of scalar return SDK functions
  [#20754](https://github.com/pulumi/pulumi/pull/20754)

- [sdkgen/{nodejs,python}] Fix scalar return protocol to allow returning secret maps
  [#20747](https://github.com/pulumi/pulumi/pull/20747)


### Miscellaneous

- [sdk/nodejs] Use Language.Link to link Node.js packages
  [#20715](https://github.com/pulumi/pulumi/pull/20715)

## 3.203.0 (2025-10-15)


### Features

- [cli/display] Display policy severity for violations
  [#20746](https://github.com/pulumi/pulumi/pull/20746)

- [cli/package] Show functions in `package info`
  [#20733](https://github.com/pulumi/pulumi/pull/20733)


### Bug Fixes

- [engine] Make sure errors from the journaler are not shown to the user
  [#20740](https://github.com/pulumi/pulumi/pull/20740)

- [backend/diy] Fix casing of stack/latest when importing stacks
  [#20727](https://github.com/pulumi/pulumi/pull/20727)

- [cli/package] Fix 'required' flag for resource inputs in `package info`
  [#20731](https://github.com/pulumi/pulumi/pull/20731)

- [programgen] Revert #20345
  [#20714](https://github.com/pulumi/pulumi/pull/20714)

- [programgen/{dotnet,nodejs}] Propagate local dependencies for parameterized packages during convert down to GenerateProject
  [#20706](https://github.com/pulumi/pulumi/pull/20706)

- [sdkgen/python] Fix python invokes for functions returning map types
  [#20719](https://github.com/pulumi/pulumi/pull/20719)


### Miscellaneous

- [sdk/python] Use Language.Link to link python packages
  [#20612](https://github.com/pulumi/pulumi/pull/20612)

## 3.202.0 (2025-10-10)


### Features

- [auto] Add SetAllConfigJson method to automation APIs
  [#20709](https://github.com/pulumi/pulumi/pull/20709)

- [cli/config] Add `--json` input support to `pulumi config set-all`
  [#19427](https://github.com/pulumi/pulumi/pull/19427)

- [cli/display] Add error summary at the end of Resource changes
  [#20658](https://github.com/pulumi/pulumi/pull/20658)

- [components/{go,nodejs}] Send component inputs to be saved in state. This brings NodeJS and Go inline with Python behaviour
  [#20357](https://github.com/pulumi/pulumi/pull/20357)

- [sdk/python] Add support for Python 3.14
  [#20433](https://github.com/pulumi/pulumi/pull/20433)

- [sdk/python] Add the `hide_diffs` resource option
  [#20655](https://github.com/pulumi/pulumi/pull/20655)


### Bug Fixes

- [engine] Fix assert when a resource that's not targeted on a destroy is marked as Delete
  [#20684](https://github.com/pulumi/pulumi/pull/20684)

- [sdk/nodejs] Allow compiled local SDKs to be parameterized
  [#20685](https://github.com/pulumi/pulumi/pull/20685)

- [sdk/nodejs] Handle RangeErrors from util.inspect stringifying error objects
  [#20705](https://github.com/pulumi/pulumi/pull/20705)

## 3.201.0 (2025-10-06)


### Features

- [sdkgen/go] Support non-object return types in functions
  [#20646](https://github.com/pulumi/pulumi/pull/20646)


### Bug Fixes

- [backend/service] Fix the --insecure flag in `pulumi login`

## 3.200.0 (2025-10-03)


### Features

- [cli] Look for .cmd and .ps1 extensions as well on Windows when looking for executables
  [#20637](https://github.com/pulumi/pulumi/pull/20637)

- [sdk/go] Add a new resource option: `HideDiffs`
  [#20631](https://github.com/pulumi/pulumi/pull/20631)

- [sdk/nodejs] Add a new resource option: `hideDiffs`
  [#20631](https://github.com/pulumi/pulumi/pull/20631)

- [sdkgen/python] Support non-object return types in functions
  [#20624](https://github.com/pulumi/pulumi/pull/20624)


### Bug Fixes

- [build] Use ruff to auto fix lints in python
  [#20644](https://github.com/pulumi/pulumi/pull/20644)

- [sdk/nodejs] Make new arguments to `initialize` optional
  [#20650](https://github.com/pulumi/pulumi/pull/20650)

- [sdkgen/nodejs] Generate a .gitignore file inside local SDKs
  [#20643](https://github.com/pulumi/pulumi/pull/20643)

- [cli/state] Treat providers that are marked as parents in a move as providers still instead of as regular resources
  [#20639](https://github.com/pulumi/pulumi/pull/20639)

- [cli/state] Exclude root stack correctly when moving resources and when --include-parents is passed

## 3.199.0 (2025-10-01)


### Features

- [cli/about] Add `pulumi about env` to help
  [#20633](https://github.com/pulumi/pulumi/pull/20633)

- [cli/{about,new}] Add environment variables to override template repository settings. The new PULUMI_TEMPLATE_GIT_REPOSITORY, PULUMI_TEMPLATE_BRANCH, PULUMI_POLICY_TEMPLATE_GIT_REPOSITORY, and PULUMI_POLICY_TEMPLATE_BRANCH environment variables allow runtime customization of template sources
  [#20615](https://github.com/pulumi/pulumi/pull/20615)

- [cli/{install,package}] Add support for package references in plugins
  [#20524](https://github.com/pulumi/pulumi/pull/20524)

- [sdk/nodejs] Pass options, name, and type to ComponentResources initialize methods
  [#20618](https://github.com/pulumi/pulumi/pull/20618)

- [cli/policy] Send vcs metadata when publishing policy packs
  [#20528](https://github.com/pulumi/pulumi/pull/20528)


### Bug Fixes

- [cli/display] Always send diag events to stderr in the diff display
  [#20632](https://github.com/pulumi/pulumi/pull/20632)

- [components] Stop including auth info in plugin name
  [#20620](https://github.com/pulumi/pulumi/pull/20620)

- [engine] Support the import option in resource transforms
  [#20586](https://github.com/pulumi/pulumi/pull/20586)

- [programgen] Fix panic in parseProxyApply when encoutering warning diagnostics
  [#20583](https://github.com/pulumi/pulumi/pull/20583)

- [sdk/nodejs] Don't attempt to serialise function values for resource inputs/outputs
  [#20621](https://github.com/pulumi/pulumi/pull/20621)

## 3.198.0 (2025-09-26)


### Features

- [engine] Expand snapshot integrity check for resources
  [#20519](https://github.com/pulumi/pulumi/pull/20519)

- [sdk/go] Refactor Go policy SDK to have access to a pulumi Context object
  [#20570](https://github.com/pulumi/pulumi/pull/20570)

- [sdk/python] Allow registered resources to be retrieved from the mock monitor for test assertions
  [#20540](https://github.com/pulumi/pulumi/pull/20540)


### Bug Fixes

- [engine] Fix snapshot integrity error with `run-program --refresh`, when a provider has a dependency that isn't being created
  [#20541](https://github.com/pulumi/pulumi/pull/20541)

- [engine] Remove unneeded data from policy summary events
  [#20589](https://github.com/pulumi/pulumi/pull/20589)

- [sdk] Fix plugin killing during cancellation
  [#20543](https://github.com/pulumi/pulumi/pull/20543)

- [sdk/go] Fix [Unm/M]arshalProperties to return nil when given nil
  [#20544](https://github.com/pulumi/pulumi/pull/20544)


### Miscellaneous

- [protobuf] Add loader_target to LanguageRuntime.LinkRequest
  [#20552](https://github.com/pulumi/pulumi/pull/20552)

- [cli/package] Move InstallPackage from cmd/packagecmd to cmd/packages
  [#20550](https://github.com/pulumi/pulumi/pull/20550)

- [cli/package] Move stdout/stderr IO out of GenSDK and LinkPackage
  [#20546](https://github.com/pulumi/pulumi/pull/20546)

- [sdk] Move PluginSpec.Install to pkg/workspace.InstallPluginContent
  [#20537](https://github.com/pulumi/pulumi/pull/20537)

- [sdk/yaml] Bump pulumi-yaml to 1.23.2
  [#20588](https://github.com/pulumi/pulumi/pull/20588)

## 3.197.0 (2025-09-17)


### Features

- [cli] Send new policy fields when publishing a policy pack

- [sdk/dotnet] Update dotnet to v3.88
  [#20512](https://github.com/pulumi/pulumi/pull/20512)


### Bug Fixes

- [engine] Fix a panic in preview, that could happen in some cases when default providers get updated
  [#20511](https://github.com/pulumi/pulumi/pull/20511)

- [components/python] Fix parenting of python components
  [#20508](https://github.com/pulumi/pulumi/pull/20508)

- [sdk/python] Fix hang when shutting down in certain error conditions
  [#20484](https://github.com/pulumi/pulumi/pull/20484)

- [sdk/python] Fix license-files entry for python package
  [#20506](https://github.com/pulumi/pulumi/pull/20506)

## 3.196.0 (2025-09-12)


### Miscellaneous

- [sdk] Add policy summary events apitypes
  [#20443](https://github.com/pulumi/pulumi/pull/20443)

- [sdk] Add new policy fields apitypes
  [#20491](https://github.com/pulumi/pulumi/pull/20491)

- [protobuf] Add support for indicating "not applicable" policies
  [#20492](https://github.com/pulumi/pulumi/pull/20492)

- [protobuf] Add new analyzer policy fields
  [#20494](https://github.com/pulumi/pulumi/pull/20494)

## 3.195.0 (2025-09-10)


### Features

- [engine] Add support for capturing program stack traces as part of resource registration
  [#20430](https://github.com/pulumi/pulumi/pull/20430)

- [sdk/go] Registered resources can now be retrieved from the mock monitor for test assertions
  [#20472](https://github.com/pulumi/pulumi/pull/20472)

- [sdk/go] The current exports map is now available for unit testing through `GetCurrentExportMap`
  [#20471](https://github.com/pulumi/pulumi/pull/20471)


### Bug Fixes

- [pkg/go] Fix an issue where v3.194.0 of the `github.com/pulumi/pulumi/pkg/v3` module depends on APIs from `github.com/pulumi/pulumi/sdk/v3` that haven't been released
  [#20487](https://github.com/pulumi/pulumi/issues/20487)

## 3.194.0 (2025-09-08)


### Features

- [cli] Log diagnostics to stderr instead of stdout
  [#20461](https://github.com/pulumi/pulumi/pull/20461)

- [cli/display] Change the default for --show-full-output from true to false
  [#20467](https://github.com/pulumi/pulumi/pull/20467)

- [cli/display] Fix the --show-full-output the flag
  [#20464](https://github.com/pulumi/pulumi/pull/20464)

- [sdk/go] Show a message that the Go program is being compiled
  [#20460](https://github.com/pulumi/pulumi/pull/20460)


### Bug Fixes

- [engine] Make ignoreChanges work better for arrays
  [#20465](https://github.com/pulumi/pulumi/pull/20465)

- [programgen] Fix panic in RewriteApplies when encountering warning diagnostics
  [#20453](https://github.com/pulumi/pulumi/pull/20453)


### Miscellaneous

- [cli] No longer require the `PULUMI_EXPERIMENTAL` flag for Private Registry template operations (`pulumi template publish`, registry-based template resolution in `pulumi new`), while registry-backed template resolution in `pulumi new` may still be disabled using `PULUMI_DISABLE_REGISTRY_RESOLVE=true pulumi new`
  [#20458](https://github.com/pulumi/pulumi/pull/20458)

- [sdk/yaml] Bump pulumi-yaml to 1.23.1

## 3.193.0 (2025-09-04)


### Bug Fixes

- [cli] Use "Private Registry", not cloud or Pulumi registry, in CLI output
  [#20436](https://github.com/pulumi/pulumi/pull/20436)

- [cli/display] Avoid printing a double new line when showing secrets in the outputs
  [#20435](https://github.com/pulumi/pulumi/pull/20435)

- [cli/display] Fix coloring of cobra error messages on windows

- [cli/{install,package}] Fix local package resolution when PULUMI_EXPERIMENTAL=true by including local packages in registry fallback logic
  [#20413](https://github.com/pulumi/pulumi/pull/20413)

- [cli/new] Fail when running with --language without --ai in non-interactive mode
  [#20415](https://github.com/pulumi/pulumi/pull/20415)

- [cli/package] Fix not using already-installed package in 'pulumi package add' when PULUMI_EXPERIMENTAL=1


### Miscellaneous

- [cli] Start the pprof server when receving SIGUSR1
  [#20392](https://github.com/pulumi/pulumi/pull/20392)

- [cli/display] Replace ijc/Gotty terminfo package with xo/terminfo
  [#20446](https://github.com/pulumi/pulumi/pull/20446)

- [cli/display] Use the passed through writer in ShowProgressOutput instead of loading a new terminfo

## 3.192.0 (2025-08-29)


### Features

- [cli/state] Add pulumi state taint/untaint commands to force replacement of resources upon next update
  [#20380](https://github.com/pulumi/pulumi/pull/20380)

- [sdk/nodejs] Add `previewDestroy` to allow dry-runs of `destroy` commands
  [#20371](https://github.com/pulumi/pulumi/pull/20371)


### Bug Fixes

- [engine] Fix a bug causing hooks to never pass correctly to remote Go components
  [#20390](https://github.com/pulumi/pulumi/pull/20390)

- [sdk/go] Fix source position information
  [#20351](https://github.com/pulumi/pulumi/pull/20351)

- [sdk/nodejs] Fix function serialisation that contains minified classes
  [#19345](https://github.com/pulumi/pulumi/pull/19345)

- [sdkgen/nodejs] Limit @types packages used during local SDK generation
  [#20387](https://github.com/pulumi/pulumi/pull/20387)

- [sdk/python] Set ThreadPoolExecutor max_workers to parallelism * 4
  [#20362](https://github.com/pulumi/pulumi/pull/20362)

- [sdk/python] Handle `-v` flag passed to policy packs
  [#20373](https://github.com/pulumi/pulumi/pull/20373)

- [sdk/python] Forward errors raised in callbacks to the caller
  [#20381](https://github.com/pulumi/pulumi/pull/20381)


### Miscellaneous

- [cli] Log stack trace when interrupted when using verbose logging
  [#20364](https://github.com/pulumi/pulumi/pull/20364)

- [cli] Print the location of the log file when running with the verbose flag
  [#20365](https://github.com/pulumi/pulumi/pull/20365)

- [sdk/python] Remove custom typing stubs
  [#20384](https://github.com/pulumi/pulumi/pull/20384)

## 3.191.0 (2025-08-21)


### Features

- [cli] Document the `PULUMI_ENABLE_STREAMING_JSON_PREVIEW` envvar.
  [#20328](https://github.com/pulumi/pulumi/pull/20328)


### Bug Fixes

- [engine] Check providers returning 'version' or '__internal' in their inputs
  [#20313](https://github.com/pulumi/pulumi/pull/20313)

- [engine] Fix a panic with `refresh --run-program`
  [#20337](https://github.com/pulumi/pulumi/pull/20337)

- [engine] Fix an infinite loop from passing unordered resources to the dependency system when using --refresh

- [programgen] Emit warnings instead of errors in non-strict mode when binding resource blocks
  [#20347](https://github.com/pulumi/pulumi/pull/20347)

- [programgen] Simplify range value types when it is derived from object of objects and warn on unknown properties
  [#20345](https://github.com/pulumi/pulumi/pull/20345)

- [programgen] Warn instead of erroring out when traversing a NoneType in PCL
  [#20342](https://github.com/pulumi/pulumi/pull/20342)

- [cli/display] Escape non-graphic characters in URNs
  [#20295](https://github.com/pulumi/pulumi/pull/20295)

- [cli/import] Disambiguate duplicate resource names by their types when importing
  [#20348](https://github.com/pulumi/pulumi/pull/20348)

- [cli/new] Don't prompt for ai or template when passing --yes
  [#20256](https://github.com/pulumi/pulumi/pull/20256)


### Miscellaneous

- [cli] Log version and CLI metadata
  [#20334](https://github.com/pulumi/pulumi/pull/20334)

- [cli/package] Pass ParameterizeParameters to SchemaFromSchemaSource
  [#20324](https://github.com/pulumi/pulumi/pull/20324)

## 3.190.0 (2025-08-15)


### Features

- [engine] Don't error on `ignoreChanges` paths that are missing old data, there is nothing to ignore in those cases and we just use the new data
  [#20278](https://github.com/pulumi/pulumi/pull/20278)


### Bug Fixes

- [cli] Fix `destroy --exclude-protected --remove` returning an error for empty stacks that could safely be removed
  [#20283](https://github.com/pulumi/pulumi/pull/20283)

- [cli] Fix `pulumi template publish` failing with relative paths by normalizing to absolute paths before archive creation
  [#20301](https://github.com/pulumi/pulumi/pull/20301)

- [cli/import] Use mapped name instead of logical name for resource references during import code generation
  [#20300](https://github.com/pulumi/pulumi/pull/20300)

- [pkg] Make TypeScript code generation use 'declare' keyword instead of definite assertion operator, to avoid setting all fields to undefined when targeting environments new enough
  [#20261](https://github.com/pulumi/pulumi/pull/20261)

- [sdkgen/nodejs] Make TypeScript a full dependency of local SDKs
  [#20272](https://github.com/pulumi/pulumi/pull/20272)


### Miscellaneous

- [build] Updates protobuf and grpc to v5, bumping dependencies in the Go, Node.js, and Python SDKs
  [#19588](https://github.com/pulumi/pulumi/pull/19588)

- [build] Update latest Go version to 1.25
  [#20284](https://github.com/pulumi/pulumi/pull/20284)

- [sdkgen/nodejs] Target ES2020 for generated SDKs
  [#20276](https://github.com/pulumi/pulumi/pull/20276)

## 3.189.0 (2025-08-12)


### Features

- [sdk] Remove CacheMS from CLIVersionResponse
  [#20264](https://github.com/pulumi/pulumi/pull/20264)

- [sdk/go] Calculate PluginInfo.Size on demand
  [#20241](https://github.com/pulumi/pulumi/pull/20241)

- [auto/python] Surface `json` option to `pulumi preview` calls in Python when using the `pulumi.automation` package.
  [#20233](https://github.com/pulumi/pulumi/pull/20233)


### Bug Fixes

- [cli/package] Fix incorrect console URLs being displayed after publishing a policy
  [#20255](https://github.com/pulumi/pulumi/pull/20255)

- [engine] Fix race when reading plugin stdout
  [#20242](https://github.com/pulumi/pulumi/pull/20242)

- [sdk/nodejs] Fix component providers when using pnpm
  [#20253](https://github.com/pulumi/pulumi/pull/20253)


### Miscellaneous

- [pkg] Make TypeScript code generation use nullish coalesce operator for required property checks, as well as state and args accessing whenever sensible

- [sdk/nodejs] Fix swapped stderr/stdout callback comments in PreviewOptions interface
  [#20250](https://github.com/pulumi/pulumi/pull/20250)

- [sdkgen] Don’t create empty maps for language specific overrides
  [#20237](https://github.com/pulumi/pulumi/pull/20237)

## 3.188.0 (2025-08-07)


### Features

- [cli] Add `--remove-backups` flag to `pulumi stack rm` for DIY backends
  [#20203](https://github.com/pulumi/pulumi/pull/20203)


### Bug Fixes

- [cli] Fix cancellation when running via some CLI wrapper tools
  [#20195](https://github.com/pulumi/pulumi/pull/20195)

- [cli] Fix concurrent read/write during plugin downloads
  [#20223](https://github.com/pulumi/pulumi/pull/20223)

- [cli] Restore terminal mode on panic
  [#20224](https://github.com/pulumi/pulumi/pull/20224)

- [engine] Fix panic in refreshes due to concurrent map writes
  [#20206](https://github.com/pulumi/pulumi/pull/20206)

- [sdkgen] Warn about refs of the form "#/resources/pulumi:providers:<pkg>"
  [#20192](https://github.com/pulumi/pulumi/pull/20192)

- [cli/display] Show changed outputs in preview
  [#20161](https://github.com/pulumi/pulumi/pull/20161)

- [cli/engine] Make `--exclude` correctly handle wildcards in all cases
  [#20158](https://github.com/pulumi/pulumi/pull/20158)

- [sdk/go] Fix running against old CLI versions without SignalAndWaitForShutdown
  [#20212](https://github.com/pulumi/pulumi/pull/20212)

- [sdk/python] Fix dependency installation in uv workspaces
  [#20218](https://github.com/pulumi/pulumi/pull/20218)


### Miscellaneous

- [cli] Update pulumi-dotnet to 3.87.0
  [#20222](https://github.com/pulumi/pulumi/pull/20222)

- [cli/env] Bump esc to v0.17.0
  [#20197](https://github.com/pulumi/pulumi/pull/20197)

## 3.187.0 (2025-07-31)


### Features

- [cli] Support for writing v4 checkpoints/deployments
  [#20159](https://github.com/pulumi/pulumi/pull/20159)

- [cli] Add support for qualified registry template names in `pulumi new`
  [#20138](https://github.com/pulumi/pulumi/pull/20138)

- [cli/import] Enable `pulumi import` to always `--generate-resources` when converting `--from` state files
  [#20178](https://github.com/pulumi/pulumi/pull/20178)

- [yaml] Allow config values to be parsed with type `object`
  [#20132](https://github.com/pulumi/pulumi/pull/20132)

- [auto/python] Allow for `on_error` callbacks in commands to capture stderr incrementally
  [#20019](https://github.com/pulumi/pulumi/pull/20019)

- [sdk/nodejs] Add option of Bun as a package manager
  [#18412](https://github.com/pulumi/pulumi/pull/18412)

- [sdk/nodejs] Copy `getRootDirectory` to the pulumi module
  [#20173](https://github.com/pulumi/pulumi/pull/20173)

- [sdk/python] Copy `get_root_directory` to the pulumi module
  [#20172](https://github.com/pulumi/pulumi/pull/20172)


### Bug Fixes

- [cli] Fix un-taring registry-backed templates which come in .tar.gz format
  [#20135](https://github.com/pulumi/pulumi/pull/20135)

- [cli] Stop passing Accept: application/x-tar to registry template download URLs to avoid signature mismatch
  [#20133](https://github.com/pulumi/pulumi/pull/20133)

- [engine] Fix a panic with `up --refresh --run-program` and resource replacements
  [#20147](https://github.com/pulumi/pulumi/pull/20147)

- [engine] Untargeted resources in `destroy` now correctly register as same steps
  [#20061](https://github.com/pulumi/pulumi/pull/20061)

- [cli/engine] Fix hang when waiting for program that would never complete
  [#20153](https://github.com/pulumi/pulumi/pull/20153)

- [sdk/nodejs] Fix delete hooks in inline automation API programs
  [#20143](https://github.com/pulumi/pulumi/pull/20143)

- [sdk/python] Set features inside construct
  [#20141](https://github.com/pulumi/pulumi/pull/20141)


### Miscellaneous

- [sdk/nodejs] Bump TypeScript target to ES2020 for plugins and policy packs
  [#20148](https://github.com/pulumi/pulumi/pull/20148)

## 3.186.0 (2025-07-25)


### Features

- [engine] Send `Cancel` message to language runtime plugins on engine shutdown
  [#20007](https://github.com/pulumi/pulumi/pull/20007)

- [engine] Pass stack tags to policy plugins on startup
  [#20084](https://github.com/pulumi/pulumi/pull/20084)

- [yaml] Expose `object` as a possible config type in preparation for `pulumi-yaml` support
  [#20129](https://github.com/pulumi/pulumi/pull/20129)


### Bug Fixes

- [cli/engine] --exclude and --exclude-protected flags now work together correctly for `destroy` commands
  [#20120](https://github.com/pulumi/pulumi/pull/20120)

- [engine] Fix a datarace in the engine event system
  [#20105](https://github.com/pulumi/pulumi/pull/20105)

- [engine] Fix a panic in the engine when running `up --refresh --run-program` and finding a deleted resource

- [sdk/nodejs] Avoid "Cannot convert object to primitive value" error when running into type errors
  [#20092](https://github.com/pulumi/pulumi/pull/20092)

- [sdk/nodejs] Don’t use automatic ESM mode when `—import` or `—require` is set
  [#20091](https://github.com/pulumi/pulumi/pull/20091)

- [sdk/nodejs] Fix callback server hang & delete hooks in Node.js
  [#20109](https://github.com/pulumi/pulumi/pull/20109)

- [sdk/nodejs] Don’t report leaked promises when we exit abnormally
  [#20128](https://github.com/pulumi/pulumi/pull/20128)

- [cli/package] Force new style Go modules to be written out when using `package add`
  [#20011](https://github.com/pulumi/pulumi/pull/20011)

- [sdk/python] Run uv sync on uv command
  [#20117](https://github.com/pulumi/pulumi/pull/20117)


### Miscellaneous

- [yaml] Update yaml to 1.21.3
  [#20118](https://github.com/pulumi/pulumi/pull/20118)

## 3.185.0 (2025-07-21)


### Features

- [cli/{install,package}] Allow using `pulumi package add` with registry identifiers
  [#19928](https://github.com/pulumi/pulumi/pull/19928)


### Bug Fixes

- [engine] Fix a snapshot integrity issue with `destroy --run-program` and resource reads
  [#20078](https://github.com/pulumi/pulumi/pull/20078)

- [sdkgen/python] Remove unnecessary `import copy`
  [#20089](https://github.com/pulumi/pulumi/pull/20089)

- [sdkgen/python] Support properties named "builtins"
  [#20085](https://github.com/pulumi/pulumi/pull/20085)

## 3.184.0 (2025-07-18)


### Features

- [sdk/go] Allow setting resource hooks in transforms
  [#20058](https://github.com/pulumi/pulumi/pull/20058)

- [sdk/nodejs] Allow setting resource hooks in transforms
  [#20057](https://github.com/pulumi/pulumi/pull/20057)


### Bug Fixes

- [auto/go] Fix refresh/destroy with inline programs and --run-program flag

- [cli/package] Fix `package add` command when using uv 0.8.0 or later
  [#20075](https://github.com/pulumi/pulumi/pull/20075)

- [sdk/nodejs] Fix before exit handler

- [programgen/python] Fix imports of packages and modules with multiple name parts, such as "devOps"
  [#20053](https://github.com/pulumi/pulumi/pull/20053)


### Miscellaneous

- [sdk/nodejs] Simplify determining the Node.js entrypoint and respect package.exports
  [#19985](https://github.com/pulumi/pulumi/pull/19985)

## 3.183.0 (2025-07-16)


### Features

- [cli] Support reading v4 checkpoints/deployments
  [#20046](https://github.com/pulumi/pulumi/pull/20046)

- [cli] Allow transforms to set resource hooks
  [#20051](https://github.com/pulumi/pulumi/pull/20051)

- [protobuf] Add hooks to TransformResourceOptions
  [#20050](https://github.com/pulumi/pulumi/pull/20050)

- [auto/{go,nodejs,python}] Support --run-program for inline programs in refresh and destroy operations
  [#19912](https://github.com/pulumi/pulumi/pull/19912)

- [cli/new] Reflect templates published with `pulumi template publish` in the results of `pulumi new`
  [#19940](https://github.com/pulumi/pulumi/pull/19940)

- [sdk/nodejs] Automatic ESM configuration
  [#19980](https://github.com/pulumi/pulumi/pull/19980)

- [sdk/python] Allow setting resource hooks in transforms
  [#20052](https://github.com/pulumi/pulumi/pull/20052)


### Bug Fixes

- [cli] Fix a panic in the `console` command when a non-existant stack was passed as a --stack argument
  [#20043](https://github.com/pulumi/pulumi/pull/20043)

- [sdk/nodejs] Try to normalize component names when auto-inferring them
  [#20048](https://github.com/pulumi/pulumi/pull/20048)

- [sdk/python/automation] Fix wrong name after stack rename
  [#20028](https://github.com/pulumi/pulumi/pull/20028)


### Miscellaneous

- [pkg] Update pulumi-java to v1.16.0
  [#20063](https://github.com/pulumi/pulumi/pull/20063)

## 3.182.0 (2025-07-14)


### Features

- [engine] Implement ResourceHooks in the engine
  [#19874](https://github.com/pulumi/pulumi/pull/19874)

- [engine] Prevent destroy without running the program if any resource have delete hooks
  [#19933](https://github.com/pulumi/pulumi/pull/19933)

- [engine] Send `Cancel` message to analyzer plugins on engine shutdown
  [#20015](https://github.com/pulumi/pulumi/pull/20015)

- [sdk/go] Implement ResourceHooks in the Go SDK
  [#20002](https://github.com/pulumi/pulumi/pull/20002)

- [sdk/nodejs] Implement ResourceHooks in the Node.js SDK
  [#19946](https://github.com/pulumi/pulumi/pull/19946)

- [sdk/python] Implement ResourceHooks in the Python SDK
  [#19876](https://github.com/pulumi/pulumi/pull/19876)


### Bug Fixes

- [cli] Fix `stack select` when local default-org differs from the service setting for default-org
  [#20010](https://github.com/pulumi/pulumi/pull/20010)

- [cli/new] Fix the AI prompt flow of pulumi new command
  [#19998](https://github.com/pulumi/pulumi/pull/19998)

- [engine] Fix an issue where the engine would not issue creates and deletes in the correct order for delete before create replacements where dependencies had changed
  [#19945](https://github.com/pulumi/pulumi/pull/19945)

- [engine] Handle cancellation during construct
  [#19976](https://github.com/pulumi/pulumi/pull/19976)

- [engine] Run after delete hooks for component resources
  [#20025](https://github.com/pulumi/pulumi/pull/20025)

- [sdk/{go,nodejs,python}] Pass resource hooks through to construct
  [#20016](https://github.com/pulumi/pulumi/pull/20016)

- [sdkgen/go] Fix panic in SDK go generator for a map[string]map[string]union type
  [#19731](https://github.com/pulumi/pulumi/pull/19731)

- [sdk/python] Log safely in Python in the presence of `PULUMI_ERROR_OUTPUT_STRING`
  [#18903](https://github.com/pulumi/pulumi/pull/18903)


### Miscellaneous

- [sdk/{go,nodejs,python}] Add PULUMI_AUTOMATION_API
  [#19974](https://github.com/pulumi/pulumi/pull/19974)

- [sdk/{go,nodejs,python}] Add type and name to ResourceHookArgs
  [#20017](https://github.com/pulumi/pulumi/pull/20017)

## 3.181.0 (2025-06-27)

### Features

- [auto/nodejs] Add `previewRefresh` to allow dry-runs of `refresh` commands
  [#19948](https://github.com/pulumi/pulumi/pull/19948)

- [auto] Support providing runProgram to `preview` and `up` in auto sdk
  [#19729](https://github.com/pulumi/pulumi/pull/19729)

- [cli] Warn more aggressively for very old CLI versions
  [#19894](https://github.com/pulumi/pulumi/pull/19894)

- [cli] Add `pulumi template publish` experimental command to publish templates to the Pulumi Registry
  [#19864](https://github.com/pulumi/pulumi/pull/19864)

- [cli/plugin] Allow `plugin run` to run local binary plugins
  [#19903](https://github.com/pulumi/pulumi/pull/19903)

- [auto/python] Add `preview_refresh` to allow dry-runs of `refresh` commands
  [#19900](https://github.com/pulumi/pulumi/pull/19900)

- [auto/python] Add `preview_destroy` to allow dry-runs of `destroy` commands
  [#19947](https://github.com/pulumi/pulumi/pull/19947)

- [engine] Add `SignalAndWaitForShutdown` RPC call
  [#19837](https://github.com/pulumi/pulumi/pull/19837)

- [engine] Add lifecycle protobuf definitions
  [#19746](https://github.com/pulumi/pulumi/pull/19746)


### Bug Fixes

- [engine] Restore asset and archive hash values after transforms
  [#19960](https://github.com/pulumi/pulumi/pull/19960)

- [cli] Make it possible for inline automation programs to be used with refresh/destroy
  [#19916](https://github.com/pulumi/pulumi/pull/19916)

- [cli] Do not assume that package sources without file path prefixes (`./`, `../`) are file paths
  [#19930](https://github.com/pulumi/pulumi/pull/19930)

- [engine] Fix untargeted resources not always being sent to stack analysis
  [#19943](https://github.com/pulumi/pulumi/pull/19943)
  [#19926](https://github.com/pulumi/pulumi/pull/19926)

- [engine] Fix a panic when mixing --target, --refresh, and provider upgrades
  [#19935](https://github.com/pulumi/pulumi/pull/19935)

- [engine] Fix transforms holding onto engine locks during execution, instead of just during collection
  [#19950](https://github.com/pulumi/pulumi/pull/19950)

- [engine] Synthesize delete steps for views during preview
  [#19952](https://github.com/pulumi/pulumi/pull/19952)

- [sdk/nodejs] Fix the use of parameterised packages and mocks
  [#19917](https://github.com/pulumi/pulumi/pull/19917)

## 3.180.0 (2025-06-26)


### Features

- [auto] Support providing runProgram to `preview` and `up` in auto sdk
  [#19729](https://github.com/pulumi/pulumi/pull/19729)

- [cli] Warn more aggressively for very old CLI versions
  [#19894](https://github.com/pulumi/pulumi/pull/19894)

- [cli] Add `pulumi template publish` experimental command to publish templates to the Pulumi Registry
  [#19864](https://github.com/pulumi/pulumi/pull/19864)

- [cli/plugin] Allow `plugin run` to run local binary plugins
  [#19903](https://github.com/pulumi/pulumi/pull/19903)

- [auto/python] Add `preview_refresh` to allow dry-runs of `refresh` commands
  [#19900](https://github.com/pulumi/pulumi/pull/19900)

- [auto/python] Add `preview_destroy` to allow dry-runs of `destroy` commands
  [#19947](https://github.com/pulumi/pulumi/pull/19947)

- [engine] Add `SignalAndWaitForShutdown` RPC call
  [#19837](https://github.com/pulumi/pulumi/pull/19837)

- [engine] Add lifecycle protobuf definitions
  [#19746](https://github.com/pulumi/pulumi/pull/19746)


### Bug Fixes

- [cli] Make it possible for inline automation programs to be used with refresh/destroy
  [#19916](https://github.com/pulumi/pulumi/pull/19916)

- [cli] Do not assume that package sources without file path prefixes (`./`, `../`) are file paths
  [#19930](https://github.com/pulumi/pulumi/pull/19930)

- [engine] Fix untargeted resources not always being sent to stack analysis
  [#19943](https://github.com/pulumi/pulumi/pull/19943)
  [#19926](https://github.com/pulumi/pulumi/pull/19926)

- [engine] Fix a panic when mixing --target, --refresh, and provider upgrades
  [#19935](https://github.com/pulumi/pulumi/pull/19935)

- [engine] Fix transforms holding onto engine locks during execution, instead of just during collection
  [#19950](https://github.com/pulumi/pulumi/pull/19950)

- [engine] Synthesize delete steps for views during preview
  [#19952](https://github.com/pulumi/pulumi/pull/19952)

- [sdk/nodejs] Fix the use of parameterised packages and mocks
  [#19917](https://github.com/pulumi/pulumi/pull/19917)

## 3.178.0 (2025-06-20)


### Features

- [protobuf] Allow providers to request to --refresh by default from partial failures


### Bug Fixes

- [auto/go] Fix destroy with debug option results in `unknown flag --debug` error
  [#19885](https://github.com/pulumi/pulumi/pull/19885)

- [backend/diy] Allow DIY backend to remove stacks that are empty except for their root stack resource, inline with the behaviour of the cloud backend
  [#19883](https://github.com/pulumi/pulumi/pull/19883)

- [auto/python] Fix parallelism issue when running inline programs with the automation API
  [#19855](https://github.com/pulumi/pulumi/pull/19855)

- [cli] Fix `pulumi stack select` unnecessarily fetching stack metadata.

The `pulumi stack select` command now only fetches stack names instead of complete metadata,
since the selection UI only displays stack names. This significantly improves performance,
especially for DIY backends where metadata fetching can be slow.

Previously, the command was fetching the same metadata as `pulumi stack ls` (last update time,
resource count, etc.) but never displaying this information to the user, causing unnecessary
delays during stack selection.
  [#19760](https://github.com/pulumi/pulumi/pull/19760)

- [cli/install] Don't consult the registry when `--file` is specified
  [#19859](https://github.com/pulumi/pulumi/pull/19859)

- [engine] Fix policy pack versions for remediations from python policy packs
  [#19856](https://github.com/pulumi/pulumi/pull/19856)

- [engine] Fix views with --refresh --run-program
  [#19877](https://github.com/pulumi/pulumi/pull/19877)


### Miscellaneous

- [ci] Make `make install` install all subprojects
  [#19892](https://github.com/pulumi/pulumi/pull/19892)

- [cli] Update dotnet, java and yaml language runtimes
  [#19896](https://github.com/pulumi/pulumi/pull/19896)

- [cli/env] Bump esc to 0.14.3
  [#19886](https://github.com/pulumi/pulumi/pull/19886)

## 3.177.0 (2025-06-13)


### Features

- [sdk/yaml] Enable support for views by default
  [#19847](https://github.com/pulumi/pulumi/pull/19847)


### Bug Fixes

- [auto/nodejs] Fix stack name in object after rename operations
  [#19836](https://github.com/pulumi/pulumi/pull/19836)

- [cli] Respect `--generate-only` when `convert`ing local SDKs

## 3.176.0 (2025-06-12)


### Features

- [engine] Enable support for views by default
  [#19813](https://github.com/pulumi/pulumi/pull/19813)

- [cli/install] Resolve plugin download URLs by referencing the Pulumi Registry
  [#19762](https://github.com/pulumi/pulumi/pull/19762)

- [cli/plugin] Improve the error message when installing unknown resource plugins
  [#19773](https://github.com/pulumi/pulumi/pull/19773)

- [sdk/go] Add experimental policy as code SDK
  [#19670](https://github.com/pulumi/pulumi/pull/19670)


### Bug Fixes

- [cli] Fix `package add` always reporting providers as crashing
  [#19769](https://github.com/pulumi/pulumi/pull/19769)

- [programgen] Fix panic in programgen

- [cli/display] Send output about installing policy packs to stderr instead of stdout
  [#19816](https://github.com/pulumi/pulumi/pull/19816)

- [sdk/{go,nodejs,python}] Fix use of parameterized packages in mocks
  [#19722](https://github.com/pulumi/pulumi/pull/19722)


### Miscellaneous

- [engine] Close SourceIterator
  [#19740](https://github.com/pulumi/pulumi/pull/19740)

- [pkg] Update go.opentelemetry.io/otel to v1.36.0
  [#19822](https://github.com/pulumi/pulumi/pull/19822)

## 3.175.0 (2025-06-05)


### Bug Fixes

- [engine] Use the new resource goal in `refresh --run-program` with aliases instead of the old one
  [#19578](https://github.com/pulumi/pulumi/pull/19578)

- [engine] Fix panic when importing resources.
  [#19750](https://github.com/pulumi/pulumi/pull/19750)

## 3.174.0 (2025-06-04)


### Features

- [auto/go] Add PolicyPacks to preview/up options
  [#19702](https://github.com/pulumi/pulumi/pull/19702)

- [engine] Overhaul of how the import option works, the engine can now import and then update a resource in a single deployment
  [#19339](https://github.com/pulumi/pulumi/pull/19339)

- [yaml] Update YAML to 1.19.2
  [#19727](https://github.com/pulumi/pulumi/pull/19727)

- [sdkgen/python] Add sdkgen for non object method invoke return values
  [#19660](https://github.com/pulumi/pulumi/pull/19660)


### Bug Fixes

- [engine] Fix loading of non-client language runtimes when running inline programs
  [#19713](https://github.com/pulumi/pulumi/pull/19713)

- [engine] Revert recent changes to the config system
  [#19721](https://github.com/pulumi/pulumi/pull/19721)

- [sdk] Fix of breaking change to WithMocks which splits interface for MethodCall
  [#19687](https://github.com/pulumi/pulumi/pull/19687)


### Miscellaneous

- [cli] Ensure logs and tracing are fully written out before exiting
  [#19714](https://github.com/pulumi/pulumi/pull/19714)

- [engine] Log callbacks requests
  [#19691](https://github.com/pulumi/pulumi/pull/19691)

- [sdk/nodejs] Require Node.js >= 20
  [#19697](https://github.com/pulumi/pulumi/pull/19697)

## 3.173.0 (2025-05-29)


### Bug Fixes

- [sdk/go] Revert breaking change to WithMocks
  [#19683](https://github.com/pulumi/pulumi/pull/19683)

## 3.172.0 (2025-05-29)


### Features

- [protobuf] Extend provider protocol to allow providers to request to --refresh resources by default
  [#19487](https://github.com/pulumi/pulumi/pull/19487)

- [sdk/go] Add sdk support for scalar call returns from providers
  [#19589](https://github.com/pulumi/pulumi/pull/19589)


### Bug Fixes

- [auto/python] Revert: Add `on_error` callback for capturing incremental stderr output, which used a library not compatible with Windows
  [#19649](https://github.com/pulumi/pulumi/pull/19649)

- [cli] Improve error message when stack select is run in non-interactive mode
  [#19628](https://github.com/pulumi/pulumi/pull/19628)

- [cli] Fix `up --refresh --run-program` to use the new program based refresh logic
  [#19667](https://github.com/pulumi/pulumi/pull/19667)

- [sdkgen] Fix data race in codegen type conversions
  [#19604](https://github.com/pulumi/pulumi/pull/19604)

- [cli/config] Warn about YAML null being read as empty string
  [#19483](https://github.com/pulumi/pulumi/pull/19483)

- [cli/display] Fix color of Copilot summarize-error so its more readable on light terminals
  [#19644](https://github.com/pulumi/pulumi/pull/19644)

- [cli/engine] Shut down plugins more gracefully when the CLI is shutting down
  [#19603](https://github.com/pulumi/pulumi/pull/19603)

- [programgen/python] Add pulumi as reserved keyword in binder to fix python codegen issues
  [#19277](https://github.com/pulumi/pulumi/pull/19277)


### Miscellaneous

- [sdk/python] Remove workaround for UWP reparse point issue
  [#19627](https://github.com/pulumi/pulumi/pull/19627)

## 3.171.0 (2025-05-21)


### Features

- [cli] Add `pulumi esc` as an alias for `pulumi env`
  [#19610](https://github.com/pulumi/pulumi/pull/19610)

- [engine] Elide `StackReference` outputs that fail to decrypt
  [#19533](https://github.com/pulumi/pulumi/pull/19533)

- [programgen] Ensure convert uses the output project directory as the working directory
  [#19582](https://github.com/pulumi/pulumi/pull/19582)

- [cli/display] Release explain-preview and summarize-error Copilot features
  [#19544](https://github.com/pulumi/pulumi/pull/19544)

- [cli/engine] Enable debugging of source based plugins, using `--attach-debugger plugin=<name>`
  [#19553](https://github.com/pulumi/pulumi/pull/19553)

- [cli/install] Allow `pulumi install` to install dependencies inside plugin project folders
  [#19580](https://github.com/pulumi/pulumi/pull/19580)

- [auto/python] Add `on_error` callback for capturing incremental stderr output
  [#19541](https://github.com/pulumi/pulumi/pull/19541)

- [programgen/nodejs] Add `callSingle` to the NodeJS SDK to support non-object method return values
  [#19387](https://github.com/pulumi/pulumi/pull/19387)

- [programgen/python] Add sdk support for scalar call returns from providers
  [#19419](https://github.com/pulumi/pulumi/pull/19419)

- [sdk/python] Add new provider interface to `pulumi.provider.experimental.provider`
  [#19080](https://github.com/pulumi/pulumi/pull/19080)

- [sdk/python] Support enum references in component providers
  [#19471](https://github.com/pulumi/pulumi/pull/19471)


### Bug Fixes

- [cli] Enumerate supported CI systems deterministically
  [#19593](https://github.com/pulumi/pulumi/pull/19593)

- [engine] Make the engine respect errors from plugin Handshake methods
  [#19595](https://github.com/pulumi/pulumi/pull/19595)

- [cli/install] Fix installation of python policies to default to virtualenv rather than site-packages
  [#19570](https://github.com/pulumi/pulumi/pull/19570)

## 3.170.0 (2025-05-15)


### Features

- [engine] The engine now defers policy pack installation to the language hosts
  [#19477](https://github.com/pulumi/pulumi/pull/19477)

- [programgen] Copy assets emitted from converter plugins to target directory of the generated projects
  [#19500](https://github.com/pulumi/pulumi/pull/19500)

- [programgen] Add GeneratedProjectDirectory to ConvertProgramRequest for converter plugins
  [#19513](https://github.com/pulumi/pulumi/pull/19513)

- [sdk/nodejs] Pass `ignoreChanges`, `replaceOnChanges`, `customTimeouts`, `retainOnDelete`, and `deletedWith` to the provider constructor
  [#19496](https://github.com/pulumi/pulumi/pull/19496)

- [sdk/nodejs] Pass `ignoreChanges`, `replaceOnChanges`, `customTimeouts`, `retainOnDelete`, and `deletedWith` to the provider constructor
  [#19494](https://github.com/pulumi/pulumi/pull/19494)


### Bug Fixes

- [auto/python] Fix hang in automation API operations
  [#19539](https://github.com/pulumi/pulumi/pull/19539)

- [cli/config] Config system now maintains types based on the YAML type from the config file
  [#19503](https://github.com/pulumi/pulumi/pull/19503)

- [cli/install] Don't overwrite versions embedded in the plugin spec


### Miscellaneous

- [engine] Split analyzer handshake into handshake and stackconfigure
  [#19506](https://github.com/pulumi/pulumi/pull/19506)

- [sdk] Add optional cache duration to CLIVersionResponse apitype
  [#19523](https://github.com/pulumi/pulumi/pull/19523)

- [sdk/go] Accept `context.Context` in `workspace.GetPluginInfo` and `workspace.GetPluginPath`.
  [#19527](https://github.com/pulumi/pulumi/pull/19527)

- [sdk/go] Accept `context.Context` wherever new `plugin.Context`s are created.
  [#19526](https://github.com/pulumi/pulumi/pull/19526)

## 3.169.0 (2025-05-08)


### Features

- [cli] Add `--run-program` to `preview` and `up` for use with `--refresh`
  [#19449](https://github.com/pulumi/pulumi/pull/19449)

- [engine] Use language runtimes `RunPlugin` method for booting policy packs

- [pkg] Add MainContext to allow for provider cancelation
  [#19445](https://github.com/pulumi/pulumi/pull/19445)

- [auto/{nodejs,python}] Add --config-file option to Automation API operations (Preview, Up, Refresh, Destroy) for NodeJS, and Python


### Bug Fixes

- [engine] Fix `refresh --run-program` hanging on non-trivial programs
  [#19448](https://github.com/pulumi/pulumi/pull/19448)

- [programgen/nodejs] Fix generating imports for functions in 3-rd party packages such as @pulumiverse/scaleway
  [#19410](https://github.com/pulumi/pulumi/pull/19410)

## 3.168.0 (2025-05-07)


### Features

- [cli] Consider unresolved references a validation error; add the `--allow-dangling-references` flag to opt out of this behaviour
  [#19216](https://github.com/pulumi/pulumi/pull/19216)

- [sdk] Support Node.js 24
  [#19420](https://github.com/pulumi/pulumi/pull/19420)

- [cli/state] Add pulumi state protect
  [#19355](https://github.com/pulumi/pulumi/pull/19355)

- [sdk/go] Update to Go 1.23
  [#19118](https://github.com/pulumi/pulumi/pull/19118)

- [sdk/go] Add a Delete method to property.Map
  [#19384](https://github.com/pulumi/pulumi/pull/19384)

- [sdk/go] Support private GitHub and GitLab instances, when installing plugins directly from a repository
  [#19377](https://github.com/pulumi/pulumi/pull/19377)

- [sdk/python] Support Resource References
  [#19226](https://github.com/pulumi/pulumi/pull/19226)


### Bug Fixes

- [engine] Adjust analyzer handshake request that stack configuration is optional
  [#19435](https://github.com/pulumi/pulumi/pull/19435)

- [cli/display] Fix race condition when rendering progress events
  [#19434](https://github.com/pulumi/pulumi/pull/19434)

- [cli/package] Make sure namespaces from Git Plugins are always lowercase
  [#19441](https://github.com/pulumi/pulumi/pull/19441)

- [cli/plugin] Allow creating analyzer plugins without config
  [#19393](https://github.com/pulumi/pulumi/pull/19393)
  [#19395](https://github.com/pulumi/pulumi/pull/19395)


### Miscellaneous

- [cli] Update yaml, java & dotnet

## 3.167.0 (2025-05-01)


### Features

- [auto/nodejs] Add `onError` callback for capturing incremental stderr output
  [#19372](https://github.com/pulumi/pulumi/pull/19372)

- [pkg] Allow for hyphens in function names
  [#19352](https://github.com/pulumi/pulumi/pull/19352)

- [auto/python] Add the ability to configure a remote executor image
  [#19304](https://github.com/pulumi/pulumi/pull/19304)

- [sdk/yaml] Update pulumi-yaml to v1.18.0
  [#19381](https://github.com/pulumi/pulumi/pull/19381)


### Bug Fixes

- [auto/nodejs] Fix flag mismatch with preview-only refresh operations
  [#19370](https://github.com/pulumi/pulumi/pull/19370)

- [cli/plugin] Allow creating analyzer plugins without config
  [#19392](https://github.com/pulumi/pulumi/pull/19392)

- [auto/python] Fix flag mismatch with preview-only refresh operations
  [#19373](https://github.com/pulumi/pulumi/pull/19373)

## 3.166.0 (2025-04-29)


### Features

- [engine] Add Handshake to analyzer plugins
  [#19328](https://github.com/pulumi/pulumi/pull/19328)

- [auto/go] Add `--exclude` and `--exclude-dependents` to the Automation API
  [#19333](https://github.com/pulumi/pulumi/pull/19333)

- [auto/python] Add `--exclude` and `--exclude-dependents` to the Automation API
  [#19310](https://github.com/pulumi/pulumi/pull/19310)

- [cli/package] Introduce `pulumi package info` to show information about a package

- [sdk/python] Decorate resources and enums with their type token
  [#19357](https://github.com/pulumi/pulumi/pull/19357)


### Bug Fixes

- [cli] Always save fully qualified stack names to the settings file
  [#19336](https://github.com/pulumi/pulumi/pull/19336)

- [engine] Fix error message when trying to load plugins in private repositories with no authentication
  [#19331](https://github.com/pulumi/pulumi/pull/19331)

- [sdk/nodejs] Return complete package descriptors for dependencies
  [#19346](https://github.com/pulumi/pulumi/pull/19346)


### Miscellaneous

- [cli/package] Mark package publish command as non-experimental
  [#19356](https://github.com/pulumi/pulumi/pull/19356)

- [sdk/python] Move pulumi.provider.experimental.provider to pulumi.provider.experimental.component

## 3.165.0 (2025-04-25)


### Features

- [cli] Add PULUMI_RUN_PROGRAM environment variable to globally set --run-program
  [#19293](https://github.com/pulumi/pulumi/pull/19293)

- [auto/{go,nodejs,python}] Add --run-program to automation api for destroy and refresh
  [#19218](https://github.com/pulumi/pulumi/pull/19218)

- [auto/nodejs] Add the ability to configure a remote executor image
  [#19286](https://github.com/pulumi/pulumi/pull/19286)

- [programgen] Support provider resources in generatehcl2definition
  [#19192](https://github.com/pulumi/pulumi/pull/19192)

- [sdk/dotnet] Update dotnet to v3.79.0
  [#19302](https://github.com/pulumi/pulumi/pull/19302)

- [cli/package] Change default registry source to private

- [sdk/nodejs] Add resourceName and resourceType to get the runtime name and type token for resources
  [#18842](https://github.com/pulumi/pulumi/pull/18842)

- [sdk/nodejs] Add `--exclude` and `--exclude-dependents` to the NodeJS Automation API
  [#19270](https://github.com/pulumi/pulumi/pull/19270)

- [sdk/python] Add bootstrap-less mode for Python component providers
  [#19198](https://github.com/pulumi/pulumi/pull/19198)

- [sdk/python] Add pulumi.type_token decorator
  [#19309](https://github.com/pulumi/pulumi/pull/19309)


### Bug Fixes

- [engine] Fix ImportID being lost from state during update operations
  [#19314](https://github.com/pulumi/pulumi/pull/19314)

- [pkg] Update Dependencies in the JSON schema
  [#19282](https://github.com/pulumi/pulumi/pull/19282)

- [cli/import] Fix an error when importing a resource that already exists with the matching ID
  [#19290](https://github.com/pulumi/pulumi/pull/19290)

- [cli/install] Handle local plugin paths with a version number
  [#19254](https://github.com/pulumi/pulumi/pull/19254)

- [cli/package] Detect readme in subdir for package publishing
  [#19298](https://github.com/pulumi/pulumi/pull/19298)

- [programgen] Fix generation of ImportID when building programs from state
  [#19237](https://github.com/pulumi/pulumi/pull/19237)

- [sdk/go] Make log message for "Hiding logs" less visible
  [#19261](https://github.com/pulumi/pulumi/pull/19261)

- [sdk/go] Improve output when plugin crashes
  [#19305](https://github.com/pulumi/pulumi/pull/19305)

- [components/nodejs] Fix component construct when the there's a namespace in the `name` field in `package.json
  [#19242](https://github.com/pulumi/pulumi/pull/19242)

- [sdk/nodejs] Don't discard non-outputty component outputs
  [#19228](https://github.com/pulumi/pulumi/pull/19228)

- [sdk/nodejs] Use PackageSpec.Dependencies for component provider dependencies
  [#19236](https://github.com/pulumi/pulumi/pull/19236)


### Miscellaneous

- [sdk/{nodejs,python}] Don’t install python/nodejs runtimes during make build
  [#19250](https://github.com/pulumi/pulumi/pull/19250)

## 3.163.0 (2025-04-16)


### Features

- [cli/display] Display [unknown] rather than output<T> in diffs
  [#19204](https://github.com/pulumi/pulumi/pull/19204)

- [programgen] Add import to HCL2 serialization as well as other missing functions
  [#19163](https://github.com/pulumi/pulumi/pull/19163)

- [programgen/{dotnet,go,nodejs,python}] Utilize resource option import in codegen for go, nodejs, python, dotnet
  [#19177](https://github.com/pulumi/pulumi/pull/19177)

- [cli/package] Save package source to `packages` in Pulumi.yaml on `package add`
  [#19157](https://github.com/pulumi/pulumi/pull/19157)

- [sdk/python] Add static pulumi_type property to resource classes
  [#19221](https://github.com/pulumi/pulumi/pull/19221)


### Bug Fixes

- [cli/new] Don't require to be logged in to retrieve templates
  [#19196](https://github.com/pulumi/pulumi/pull/19196)

- [engine] Fix ReplaceOnChanges being respected during deleteBeforeReplace checks
  [#19188](https://github.com/pulumi/pulumi/pull/19188)

- [programgen/go] Fix handling of build metadata in provider versions
  [#19149](https://github.com/pulumi/pulumi/pull/19149)

- [sdk/python] Support optional types using 3.10 union syntax
  [#19207](https://github.com/pulumi/pulumi/pull/19207)


### Miscellaneous

- [sdk/nodejs] Target ES2020 instead of ES2016
  [#19191](https://github.com/pulumi/pulumi/pull/19191)

## 3.162.0 (2025-04-09)


### Bug Fixes

- [sdk/nodejs] Add back the @pulumi/pulumi/queryable module used by @pulumi/policy
  [#19172](https://github.com/pulumi/pulumi/pull/19172)

## 3.161.0 (2025-04-09)


### Features

- [yaml] Upgrade yaml to 1.16.0
  [#19148](https://github.com/pulumi/pulumi/pull/19148)
  [#19143](https://github.com/pulumi/pulumi/pull/19143)

- [sdk/dotnet] Upgrade dotnet to v3.78.0
  [#19148](https://github.com/pulumi/pulumi/pull/19148)

- [sdk/go] Add `property.Path` and associated functions.
  [#17500](https://github.com/pulumi/pulumi/pull/17500)

- [sdk/go] Make `property.Value` immutable
  [#17500](https://github.com/pulumi/pulumi/pull/17500)

- [sdk/java] Upgrade Java to 1.9.0
  [#19148](https://github.com/pulumi/pulumi/pull/19148)

- [sdk/python] Add enum support for Python component schema inference
  [#19072](https://github.com/pulumi/pulumi/pull/19072)


### Bug Fixes

- [cli/new] Avoid creating a main.py file when chosing the uv toolchain
  [#19154](https://github.com/pulumi/pulumi/pull/19154)

- [cli/package] Fix schema versioning when explicit package version is given

- [components/nodejs] Fix schema inference for optional boolean properties
  [#19133](https://github.com/pulumi/pulumi/pull/19133)

- [cli/plugin] Fix slowness of workspace.DetectProjectFromPath affecting pulumi convert timings
  [#19082](https://github.com/pulumi/pulumi/pull/19082)

- [sdk/python] Serialize component description to the JSON schema
  [#19093](https://github.com/pulumi/pulumi/pull/19093)

- [sdk/python] Return an InputPropertyError for invalid enum values
  [#19116](https://github.com/pulumi/pulumi/pull/19116)

- [sdk/python] Properties used in component outputs are never plain
  [#19135](https://github.com/pulumi/pulumi/pull/19135)


### Miscellaneous

- [protobuf] Remove StreamInvoke from the Provider service
  [#19129](https://github.com/pulumi/pulumi/pull/19129)

## 3.160.0 (2025-04-01)


### Features

- [cli] Add `--run-program` support to `pulumi destroy`
  [#19044](https://github.com/pulumi/pulumi/pull/19044)

- [cli] Improve the usability and expressiveness of the pulumi watch command.
  [#19083](https://github.com/pulumi/pulumi/pull/19083)

- [programgen/go] Generated Go programs now target Go 1.23
  [#19026](https://github.com/pulumi/pulumi/pull/19026)


### Bug Fixes

- [sdk/nodejs] Fix names in type references in components
  [#19066](https://github.com/pulumi/pulumi/pull/19066)

- [sdk/nodejs] Fix SDK generation for components that use resource references and are namespaced


### Miscellaneous

- [cli] Update pulumi-language-dotnet to 3.77.0
  [#19053](https://github.com/pulumi/pulumi/pull/19053)

- [cli] Update moby/moby to 26.1.5
  [#19081](https://github.com/pulumi/pulumi/pull/19081)

- [cli/package] Update `package add` command format string to show that file paths to packages can also be used
  [#19003](https://github.com/pulumi/pulumi/pull/19003)

## 3.159.0 (2025-03-27)


### Features

- [auto/nodejs] Add the `--preview-only` option for `destroy` in the NodeJS Automation API
  [#19030](https://github.com/pulumi/pulumi/pull/19030)

- [auto/python] Add `--preview-only` option for `destroy` in the Python Automation API
  [#19028](https://github.com/pulumi/pulumi/pull/19028)

- [cli/new] Allow `pulumi new` to use templates defined in the Pulumi Cloud
  [#18627](https://github.com/pulumi/pulumi/pull/18627)

- [components/nodejs] Construct components based on explicit component classes
  [#18996](https://github.com/pulumi/pulumi/pull/18996)

- [cli/package] Support GITHUB_TOKEN and GITLAB_TOKEN in `pulumi package add` for Git packages
  [#18991](https://github.com/pulumi/pulumi/pull/18991)

- [cli/package] Stop allowing overriding namespace in PulumiPlugin.yaml, start inferring it for Git plugins
  [#19016](https://github.com/pulumi/pulumi/pull/19016)

- [programgen/nodejs] Add canOutput code generation and conformance tests
  [#18897](https://github.com/pulumi/pulumi/pull/18897)

- [sdk/nodejs] Allow namespace for components to be set in PulumiPlugin.yaml
  [#18982](https://github.com/pulumi/pulumi/pull/18982)

- [sdk/nodejs] Run componentProviderHost automatically in RunPlugin if any Components are exported
  [#18984](https://github.com/pulumi/pulumi/pull/18984)

- [sdk/python] Avoid error messages due to missing a missing implementation of `GetRequiredPackages` in the Python Automation API server
  [#19020](https://github.com/pulumi/pulumi/pull/19020)

- [sdk/python] Pass list of components to component_provider_host
  [#19021](https://github.com/pulumi/pulumi/pull/19021)


### Bug Fixes

- [programgen] Fix plugin resolution in convert
  [#19040](https://github.com/pulumi/pulumi/pull/19040)

- [programgen/nodejs] Fix references to variables that were renamed due to keyword overlap etc in resource attributes
  [#19041](https://github.com/pulumi/pulumi/pull/19041)

- [cli/package] Use correct local path for Git based components with a version tag
  [#19023](https://github.com/pulumi/pulumi/pull/19023)

- [sdk/python] Set name and namespace via component_provider_host
  [#18985](https://github.com/pulumi/pulumi/pull/18985)


### Miscellaneous

- [cli] Update language plugins to java@1.8.0 and yaml@1.15.1

## 3.158.0 (2025-03-24)


### Features

- [sdkgen] Aliases in provider schemas can now be set with just an array of strings for the aliased types
  [#18925](https://github.com/pulumi/pulumi/pull/18925)

- [cli/engine] Allow targets to be excluded with the `--exclude` flag. `--exclude-dependents` can also be used to exclude all children of an excluded target as well
  [#18828](https://github.com/pulumi/pulumi/pull/18828)

- [sdk/{go,python}] Add pulumiResourceName and pulumiResourceType to get the runtime name and type token for resources
  [#18959](https://github.com/pulumi/pulumi/pull/18959)

- [cli/{install,package}] Install package SDKs on `pulumi install`
  [#18940](https://github.com/pulumi/pulumi/pull/18940)

- [programgen/nodejs] Add tryOutput generation to nodejs
  [#18852](https://github.com/pulumi/pulumi/pull/18852)

- [sdk/{nodejs,python}] Report an error when no components are found
  [#18988](https://github.com/pulumi/pulumi/pull/18988)

- [cli/package] Add experimental package publishing command
  [#18818](https://github.com/pulumi/pulumi/pull/18818)

- [cli/package] Allow overriding name and namespace of plugins in PulumiPlugin.yaml
  [#18990](https://github.com/pulumi/pulumi/pull/18990)

- [sdk/yaml] Upgrade pulumi-yaml to 1.15.0
  [#19002](https://github.com/pulumi/pulumi/pull/19002)


### Bug Fixes

- [cli/display] Don't print "same" outputs in `--refresh`
  [#18943](https://github.com/pulumi/pulumi/pull/18943)

- [engine sdk/go] Allow retain on delete to be overridden back to false by child resources that inherit it
  [#18956](https://github.com/pulumi/pulumi/pull/18956)

- [cli/{install,package}] Avoid duplicate packages in requirements.txt
  [#18972](https://github.com/pulumi/pulumi/pull/18972)

- [cli/state] State rename no longer overly strictly validates resources names
  [#18938](https://github.com/pulumi/pulumi/pull/18938)

- [pkg] The `refresh` command now respects `TargetDependents`
  [#18905](https://github.com/pulumi/pulumi/pull/18905)

- [sdk/python] Report better error messages for various error cases
  [#18983](https://github.com/pulumi/pulumi/pull/18983)

- [sdk/python] Remove the dev dependency on `pytest-watch`
  [#19008](https://github.com/pulumi/pulumi/pull/19008)

## 3.157.0 (2025-03-18)


### Features

- [engine] Allow protect to be overridden back to false by child resources that inherit it

- [engine] Add an envvar PULUMI_PARALLEL_DIFF to run diff calculations in parallel
  [#18872](https://github.com/pulumi/pulumi/pull/18872)

- [yaml] Introduce the packages section in Pulumi.yaml
  [#18917](https://github.com/pulumi/pulumi/pull/18917)

- [sdk/go] Add a Parent option to AnalyzerResourceOptions
  [#18927](https://github.com/pulumi/pulumi/pull/18927)

- [sdk/nodejs] Add support for resource referenced in component provider
  [#18885](https://github.com/pulumi/pulumi/pull/18885)

- [sdkgen/nodejs] Change Node.js code generation to use @types/node of version 18 instead of 14
  [#18922](https://github.com/pulumi/pulumi/pull/18922)

- [cli/package] Disambiguate packages with a different namespace than "pulumi"
  [#18418](https://github.com/pulumi/pulumi/pull/18418)

- [cli] Add parallel stack fetching for DIY backends (AWS S3, Azure Blob, GCP Storage) to improve performance when selecting stacks. Configure with PULUMI_DIY_BACKEND_PARALLEL environment variable.
  [#18909](https://github.com/pulumi/pulumi/pull/18909)


### Bug Fixes

- [cli/package] Fix explicitly named package names in NodeJS
  [#18933](https://github.com/pulumi/pulumi/pull/18933)

- [sdkgen/dotnet] Support parameterization in generated remote component resources for .NET
  [#18699](https://github.com/pulumi/pulumi/pull/18699)


### Miscellaneous

- [cli] Remove `query` command
  [#18891](https://github.com/pulumi/pulumi/pull/18891)

## 3.156.0 (2025-03-13)


### Bug Fixes

- [sdk/go] Fix overriding protect in child resources

- [sdk/python] Fix mapping input names in Construct recursively in component providers
  [#18864](https://github.com/pulumi/pulumi/pull/18864)

## 3.155.0 (2025-03-12)


### Features

- [engine] Add batch encryption for snapshot serialization to increase performance working with many secrets
  [#18743](https://github.com/pulumi/pulumi/pull/18743)

- [sdk/dotnet] Upgrade pulumi dotnet to 3.76.1
  [#18853](https://github.com/pulumi/pulumi/pull/18853)


### Bug Fixes

- [cli/display] Fix a timestamp inconsistency between the JSON display and the engine event log
  [#18838](https://github.com/pulumi/pulumi/pull/18838)

- [engine] Engine will respect cgroup limits for --parallel
  [#18815](https://github.com/pulumi/pulumi/pull/18815)

- [engine] Return an error on malformed provider references rather than ignoring them
  [#18854](https://github.com/pulumi/pulumi/pull/18854)


### Miscellaneous

- [ci] Run CI with Go 1.23 and 1.24
  [#18841](https://github.com/pulumi/pulumi/pull/18841)

## 3.154.0 (2025-03-07)


### Features

- [cli] Set the --parallel flag with PULUMI_PARALLEL environment variable
  [#18782](https://github.com/pulumi/pulumi/pull/18782)

- [engine] Pass URN and ID to providers Configure method
  [#18807](https://github.com/pulumi/pulumi/pull/18807)

- [yaml] Upgrade pulumi-yaml to 1.14.1
  [#18819](https://github.com/pulumi/pulumi/pull/18819)

- [cli/{config,state}] Support a PULUMI_STACK environment variable for selecting your stack
  [#18717](https://github.com/pulumi/pulumi/pull/18717)

- [auto/go] Add the ability to rename the given stack to the Go Automation API
  [#18723](https://github.com/pulumi/pulumi/pull/18723)

- [auto/go] Automation API for Go now permits setting --diff flag on refresh
  [#18792](https://github.com/pulumi/pulumi/pull/18792)

- [cli/install] Correctly marshal PluginSpec in GetRequiredPackages, so pulumi install can install git plugins
  [#18786](https://github.com/pulumi/pulumi/pull/18786)

- [auto/nodejs] Add `stack rename` to the NodeJS Automation API
  [#18696](https://github.com/pulumi/pulumi/pull/18696)

- [auto/python] Add the ability to rename the given stack to the Python Automation API
  [#18712](https://github.com/pulumi/pulumi/pull/18712)

- [sdk/python] Log a warning when trying to convert outputs to strings now logs a warning
  [#18790](https://github.com/pulumi/pulumi/pull/18790)


### Bug Fixes

- [cli] Stack selections will now always be saved as if `stack select` had been used
  [#14519](https://github.com/pulumi/pulumi/pull/14519)

- [cli/plugin] Fix plugin "exited prematurely" false positives
  [#18793](https://github.com/pulumi/pulumi/pull/18793)

## 3.153.1 (2025-02-28)


### Bug Fixes

- [programgen] Fix concurrent map write panics in the caching mapper
  [#18746](https://github.com/pulumi/pulumi/pull/18746)

- [sdk/python] Fix `get_organization` returning `None` from older SDKs
  [#18769](https://github.com/pulumi/pulumi/pull/18769)

## 3.153.0 (2025-02-27)


### Features

- [sdkgen/dotnet] Update pulumi-dotnet to v3.75.2

- [auto/python] Add `--preview-only` to the `refresh` command in the Python Automation API
  [#18674](https://github.com/pulumi/pulumi/pull/18674)

- [sdk/{dotnet,go,java,nodejs,python,yaml}] Add the ability to lookup project root from sdks, equivalent to path.root in Terraform
  [#18595](https://github.com/pulumi/pulumi/pull/18595)


### Bug Fixes

- [cli] Make policy rm and stack rm non-interactive when requested
  [#18708](https://github.com/pulumi/pulumi/pull/18708)

- [engine] Fix a panic when importing a stack reference
  [#18704](https://github.com/pulumi/pulumi/pull/18704)

- [cli/new] Report all errors from git clone for multiple refs.
  [#18702](https://github.com/pulumi/pulumi/pull/18702)

- [cli/package] Correctly deal with subdirs in package add when no version number is specified
  [#18605](https://github.com/pulumi/pulumi/pull/18605)

- [cli/package] Improve disambiguation for package loading when a name is passed in
  [#18709](https://github.com/pulumi/pulumi/pull/18709)

- [programgen/dotnet] Fix generating SDKs for .NET projects when using pulumi convert
  [#18510](https://github.com/pulumi/pulumi/pull/18510)

- [sdkgen/dotnet] Revert provider SDKs to target net6
  [#18729](https://github.com/pulumi/pulumi/pull/18729)

- [sdk/{go,nodejs,python}] Exclude resource references from property dependencies for packaged components
  [#18620](https://github.com/pulumi/pulumi/pull/18620)

- [sdk/nodejs] Fix incorrect dependencies due to missing await
  [#17629](https://github.com/pulumi/pulumi/pull/17629)

- [sdk/nodejs] Fix searching for pulumi packages past junction points on Windows
  [#18715](https://github.com/pulumi/pulumi/pull/18715)


### Miscellaneous

- [sdk/python] Fix merge method typing for ResourceOptions and Invoke*Options
  [#18061](https://github.com/pulumi/pulumi/pull/18061)

## 3.152.0 (2025-02-21)


### Bug Fixes

- [auto] Fix `up` with nested secret in config file
  [#18676](https://github.com/pulumi/pulumi/pull/18676)

- [cli] Fix mapping in the presence of hardcoded entries
  [#18680](https://github.com/pulumi/pulumi/pull/18680)

## 3.151.0 (2025-02-21)


### Features

- [engine] Changes to source position metadata will be batched in the snapshot system
  [#18579](https://github.com/pulumi/pulumi/pull/18579)

- [cli/display] Add --show-secrets args to pulumi up and pulumi preview, showing secrets in the CLI output. Fixing #9830
  [#18503](https://github.com/pulumi/pulumi/pull/18503)

- [auto/go] Include stderr when InstallPulumiCommand fails
  [#18549](https://github.com/pulumi/pulumi/pull/18549)

- [auto/nodejs] Add the `--preview-only` flag to the `refresh` command in the NodeJS Automation API
  [#18662](https://github.com/pulumi/pulumi/pull/18662)

- [auto/nodejs] Support `--clear-pending-creates` for the `refresh` command in the NodeJS automation API
  [#18653](https://github.com/pulumi/pulumi/pull/18653)

- [cli/package] Support parameterizing providers when calling `get-mapping`

- [auto/python] Add `--clear-pending-creates` to the `refresh` command in the Python Automation API
  [#18658](https://github.com/pulumi/pulumi/pull/18658)

- [backend/service] Don't send "gitHub:owner" and "gitHub:repo" tags to the service.
  [#18489](https://github.com/pulumi/pulumi/pull/18489)

- [backend/service] Add bulk encrypte service types
  [#18588](https://github.com/pulumi/pulumi/pull/18588)

- [programgen] Add conformance test for dynamic lists and returns
  [#18424](https://github.com/pulumi/pulumi/pull/18424)

- [programgen] Implement a first version of `try` in PCL
  [#18454](https://github.com/pulumi/pulumi/pull/18454)

- [programgen] Implement a version of can in PCL
  [#18571](https://github.com/pulumi/pulumi/pull/18571)

- [programgen] Support parameterized mapping from source ecosystems (e.g. Terraform) to Pulumi when converting programs

- [sdk/nodejs] [Experimental/Components] Add infrastructure for component discovery and schema inference
  [#18580](https://github.com/pulumi/pulumi/pull/18580)

- [sdk/nodejs] [Experimental/Components] Infer simple inputs/outputs and optionality
  [#18590](https://github.com/pulumi/pulumi/pull/18590)

- [sdk/nodejs] [Experimental/Components] Instantiate components
  [#18583](https://github.com/pulumi/pulumi/pull/18583)

- [sdk/nodejs] [Experimental/Components]: Handle ComplexType
  [#18602](https://github.com/pulumi/pulumi/pull/18602)

- [sdk/nodejs] [Experimental/Components] Hook up inputs & outputs in the provider
  [#18600](https://github.com/pulumi/pulumi/pull/18600)

- [sdk/nodejs] [Experimental/Components] Infer input types
  [#18597](https://github.com/pulumi/pulumi/pull/18597)

- [sdk/python] [Experimental/Components] Handle Assets and Archives
  [#18513](https://github.com/pulumi/pulumi/pull/18513)

- [sdk/python] [Experimental/Components]: Infer type and property descriptions
  [#18540](https://github.com/pulumi/pulumi/pull/18540)


### Bug Fixes

- [cli] Fix nesting directories when generating multiple sdks
  [#18332](https://github.com/pulumi/pulumi/pull/18332)

- [cli] Fix a panic in `help new` when local templates weren't present
  [#18661](https://github.com/pulumi/pulumi/pull/18661)

- [engine] Send parent URN to resource transforms
  [#18642](https://github.com/pulumi/pulumi/pull/18642)

- [engine] The engine will now call DiffConfig on explict providers to decide replace semantics, this matches the behaviour for default providers
  [#18509](https://github.com/pulumi/pulumi/pull/18509)

- [engine] Don't overwrite schema versions if they exist
  [#18672](https://github.com/pulumi/pulumi/pull/18672)

- [pkg] Do not cache schema if we never read it back
  [#18618](https://github.com/pulumi/pulumi/pull/18618)

- [cli/config] Fix reading YAML config with uint64 sized numbers
  [#18582](https://github.com/pulumi/pulumi/pull/18582)

- [sdk/nodejs] Improve type inference for `output` and `Unwrap` when used on tuples
  [#18652](https://github.com/pulumi/pulumi/pull/18652)

- [cli/package] Avoid panic'ing when the project file is invalid
  [#18537](https://github.com/pulumi/pulumi/pull/18537)

- [sdk/python] [Experimental/Components] Detect more map and array types
  [#18546](https://github.com/pulumi/pulumi/pull/18546)

- [sdk/python] [Experimental/Components] Return Python stack trace on error
  [#18558](https://github.com/pulumi/pulumi/pull/18558)

- [sdk/python] Fix source position information to point to user code, not provider SDKs
  [#18575](https://github.com/pulumi/pulumi/pull/18575)


### Miscellaneous

- [sdk/dotnet] Update dotnet to 8.0 LTS
  [#18619](https://github.com/pulumi/pulumi/pull/18619)

## 3.150.0 (2025-02-11)


### Features

- [cli/state] Add `--all` to `state delete`
  [#18502](https://github.com/pulumi/pulumi/pull/18502)

- [sdk/python] [Experimental/Components] Check for required inputs
  [#18487](https://github.com/pulumi/pulumi/pull/18487)

- [sdk/python] [Experimental/Components] Infer plain types
  [#18483](https://github.com/pulumi/pulumi/pull/18483)


### Bug Fixes

- [engine] Fix a potential panic for corrupted secret values
  [#18501](https://github.com/pulumi/pulumi/pull/18501)

- [engine] Apply autonaming strategy only to custom resources, not components
  [#18523](https://github.com/pulumi/pulumi/pull/18523)

- [sdk/python] [Experimental/Components] Throw an error when encountring resource references
  [#18485](https://github.com/pulumi/pulumi/pull/18485)


### Miscellaneous

- [pkg] Change BulkDecrypt to return list instead of map
  [#18486](https://github.com/pulumi/pulumi/pull/18486)

## 3.149.0 (2025-02-07)


### Features

- [cli] Update `pulumi-java` to 1.2.0

- [cli/display] Always print resource summaries in preview, even after errors
  [#18465](https://github.com/pulumi/pulumi/pull/18465)

- [cli/plugin] Improve the warning when using plugins from PATH
  [#18476](https://github.com/pulumi/pulumi/pull/18476)

- [engine] Deployments continue past delete errors due to protect
  [#18396](https://github.com/pulumi/pulumi/pull/18396)

- [sdk/python] [Experimental/Components] Add infrastructure to bootstrap providers from component resources
  [#18403](https://github.com/pulumi/pulumi/pull/18403)
  [#18401](https://github.com/pulumi/pulumi/pull/18401)

- [sdk/python] [Experimental/Components] Analyze ComponentResource properties
  [#18403](https://github.com/pulumi/pulumi/pull/18403)

- [sdk/python] [Experimental/Components] Infer ComplexTypes for ComponentResources
  [#18405](https://github.com/pulumi/pulumi/pull/18405)

- [sdk/python] [Experimental/Components] Handle complex types in inputs and outputs
  [#18419](https://github.com/pulumi/pulumi/pull/18419)

- [sdk/python] [Experimental/Components] Support array types in component schema inference
  [#18469](https://github.com/pulumi/pulumi/pull/18469)

- [sdk/python] [Experimental/Components] Support dict types in component schema inference
  [#18472](https://github.com/pulumi/pulumi/pull/18472)


### Bug Fixes

- [engine] Filter __internal keys when calling providers DiffConfig
  [#18440](https://github.com/pulumi/pulumi/pull/18440)

- [engine] The engine will correctly use old state for provider config with no reported differences
  [#18411](https://github.com/pulumi/pulumi/pull/18411)

- [cli/config] Fix setting indexed top-level config keys
  [#18444](https://github.com/pulumi/pulumi/pull/18444)

- [cli/import] Fix the declaration of parameterized providers in import JSON files
  [#18450](https://github.com/pulumi/pulumi/pull/18450)

- [sdk/go] Provide a better error message when a Go program can't be run
  [#18383](https://github.com/pulumi/pulumi/pull/18383)

- [cli/package] Allow https:// prefixes for Git repository URLs
  [#18380](https://github.com/pulumi/pulumi/pull/18380)

- [cli/package] Fix package add and code generation when package name contains dashes in Go
  [#18457](https://github.com/pulumi/pulumi/pull/18457)

- [sdk/python] [Experimental/Components] Handle inputs and outputs
  [#18408](https://github.com/pulumi/pulumi/pull/18408)

## 3.148.0 (2025-01-31)


### Features

- [cli/config] Introduce `--type` flag for `config set`
  [#18287](https://github.com/pulumi/pulumi/pull/18287)

- [cli/new] Improve docs for disambiguating repositories on hosts where the URL is ambiguous
  [#18379](https://github.com/pulumi/pulumi/pull/18379)

- [cli/package] Automatically get latest version for git based plugins if none is specified
  [#18215](https://github.com/pulumi/pulumi/pull/18215)

- [cli/package] Allow plugins from git sources to live in subdirectories in the repository
  [#18322](https://github.com/pulumi/pulumi/pull/18322)

- [sdk/python] Support commits in prerelease versions of generated Python SDKs
  [#18289](https://github.com/pulumi/pulumi/pull/18289)


### Bug Fixes

- [cli/config] Fix parsing of config keys with paths and colons in path segments
  [#18378](https://github.com/pulumi/pulumi/pull/18378)

- [engine] Fix some plugin context leaks, which could leave plugin processes running on exit
  [#18373](https://github.com/pulumi/pulumi/pull/18373)

- [cli/package] Respect virtualenv option in package add/link
  [#18319](https://github.com/pulumi/pulumi/pull/18319)

- [programgen/nodejs] Handle keyword overlap of "this" keyword for local variables
  [#18177](https://github.com/pulumi/pulumi/pull/18177)

- [sdk/nodejs] Fix debug strings triggering the Output toString error
  [#18016](https://github.com/pulumi/pulumi/pull/18016)

- [sdk/nodejs] Use the corepack executable from dev dependencies
  [#18393](https://github.com/pulumi/pulumi/pull/18393)

- [sdk/python] Allow Pip 25
  [#18343](https://github.com/pulumi/pulumi/pull/18343)

- [sdk/python] Make RunPlugin default to using a virtualenv
  [#18371](https://github.com/pulumi/pulumi/pull/18371)


### Miscellaneous

- [sdk/{dotnet,java}] Update Java to 1.1.0 and Dotnet to 3.72.0
  [#18394](https://github.com/pulumi/pulumi/pull/18394)

- [sdkgen] Align pulumi.json and schema.go
  [#18334](https://github.com/pulumi/pulumi/pull/18334)

## 3.147.0 (2025-01-21)


### Features

- [cli] Update go.mod to require go1.22
  [#18274](https://github.com/pulumi/pulumi/pull/18274)

- [cli/config] Improve documentation for pulumi config set
  [#18285](https://github.com/pulumi/pulumi/pull/18285)

- [cli/package] Allow short hashes as versions in package add
  [#18277](https://github.com/pulumi/pulumi/pull/18277)

- [cli/{package,plugin}] Support getting plugins from remote git sources
  [#17827](https://github.com/pulumi/pulumi/pull/17827)


### Bug Fixes

- [engine] Skip acquiring program packages during refresh when running inline automation programs
  [#18283](https://github.com/pulumi/pulumi/pull/18283)

- [sdk/nodejs] Avoid unnecessary Node.js installations
  [#18293](https://github.com/pulumi/pulumi/pull/18293)

- [sdk/{nodejs,python}] Fix handling of DependencyResource when checking invoke deps
  [#18275](https://github.com/pulumi/pulumi/pull/18275)

- [sdk/{nodejs,python}] Permit output arguments in plain invokes for backwards compatibility
  [#18304](https://github.com/pulumi/pulumi/pull/18304)


### Miscellaneous

- [sdk/python] Manage the publish dependencies in pyproject.toml
  [#18261](https://github.com/pulumi/pulumi/pull/18261)

## 3.146.0 (2025-01-15)


### Features

- [cli] Allow specifying a version with `pulumi convert --from=<plugin>@<version>`
  [#18220](https://github.com/pulumi/pulumi/pull/18220)

- [cli] Enable Autonaming Configuration in non-experimental mode
  [#18228](https://github.com/pulumi/pulumi/pull/18228)

- [cli] Retrieve Git metadata from the environment if not running in a repository
  [#12871](https://github.com/pulumi/pulumi/pull/12871)

- [pkg] Add a `call` intrinsic to PCL
  [#18206](https://github.com/pulumi/pulumi/pull/18206)

- [auto/go] Add `Color` option to `optdestroy`, `optpreview`, `optrefresh`, and `optup` packages to allow explicit configuration of output color.
  [#18184](https://github.com/pulumi/pulumi/pull/18184)

- [cli/import] Add support for parameterized packages to `pulumi import`
  [#18038](https://github.com/pulumi/pulumi/pull/18038)

- [cli/import] Import can now import resources from parameterized providers
  [#18039](https://github.com/pulumi/pulumi/pull/18039)

- [cli/new] Add support for Copilot templates
  [#16825](https://github.com/pulumi/pulumi/pull/16825)


### Bug Fixes

- [auto/go] Fix rejection of `nil` inline programs in the Go automation API
  [#18214](https://github.com/pulumi/pulumi/pull/18214)

- [sdk/go] Improve error messages for wrong stack output types
  [#18245](https://github.com/pulumi/pulumi/pull/18245)

- [sdk/{nodejs,python}] Wait for resource in the input property dependencies
  [#18204](https://github.com/pulumi/pulumi/pull/18204)

- [cli/plugin] Show plugin kind in plugin rm correctly.  Also show the usage string if the plugin type is incorrect
  [#18179](https://github.com/pulumi/pulumi/pull/18179)

- [cli/plugin] Passthrough unstructured logs from dynamic providers
  [#18253](https://github.com/pulumi/pulumi/pull/18253)

- [sdk/python] Fix callbackserver shutdown
  [#18190](https://github.com/pulumi/pulumi/pull/18190)

## 3.145.0 (2025-01-07)


### Features

- [auto/go] Support --clear-pending-creates for refresh command in Go Automation API for preview refresh and refresh operations.
  [#18101](https://github.com/pulumi/pulumi/pull/18101)

- [programgen/{java,sdkgen/java}] Only use gRPC to communicate with the Java host
  [#18138](https://github.com/pulumi/pulumi/pull/18138)

- [cli/package] Support bridging to terraform providers automatically in pulumi convert
  [#17992](https://github.com/pulumi/pulumi/pull/17992)

- [sdk/go] Implement deferred output for the Go SDK and program-gen
  [#17885](https://github.com/pulumi/pulumi/pull/17885)


### Bug Fixes

- [cli] Fix TestPackageAddGoParameterized to utilize version path
  [#18150](https://github.com/pulumi/pulumi/pull/18150)

- [cli/engine] Clarify the usage string for the --expect-no-changes flag
  [#18105](https://github.com/pulumi/pulumi/pull/18105)

- [auto/go] Return error if no inline program specified
  [#18086](https://github.com/pulumi/pulumi/pull/18086)

- [auto/go] Interrupt programs gracefully when the context is canceled
  [#18124](https://github.com/pulumi/pulumi/pull/18124)

- [cli/new] Provide a better error message when pulumi new --ai generates a program with errors
  [#18091](https://github.com/pulumi/pulumi/pull/18091)

- [cli/new] Provide a more meaningful message for the --language flag
  [#18092](https://github.com/pulumi/pulumi/pull/18092)

- [engine] Enable `pulumi:pulumi:getResource` to hydrate `Read` resources
  [#18070](https://github.com/pulumi/pulumi/pull/18070)

- [programgen] Allow for case-insensitive terraform convert source
  [#18111](https://github.com/pulumi/pulumi/pull/18111)

- [programgen/go] Fix importing module names in Go programs that aren't lower-case
  [#18113](https://github.com/pulumi/pulumi/pull/18113)

- [sdk/go] Fix panic when diffing computed property values
  [#18104](https://github.com/pulumi/pulumi/pull/18104)

- [sdk/go] Avoid calling invokes with dependencies on unknown resources
  [#18133](https://github.com/pulumi/pulumi/pull/18133)

- [sdk/nodejs] Fix source maps when using jest
  [#18108](https://github.com/pulumi/pulumi/pull/18108)

- [sdk/nodejs] Avoid calling invokes with dependencies on unknown resources
  [#18152](https://github.com/pulumi/pulumi/pull/18152)

- [sdk/python] Fix reading pulumi-plugin.json when using the uv toolchain
  [#18107](https://github.com/pulumi/pulumi/pull/18107)

- [sdk/python] Fix ListPackages when using uv
  [#18121](https://github.com/pulumi/pulumi/pull/18121)

- [sdk/python] Fix dynamic providers when using Poetry or uv
  [#18126](https://github.com/pulumi/pulumi/pull/18126)

- [sdk/python] Fix prerelease version
  [#18125](https://github.com/pulumi/pulumi/pull/18125)

- [sdk/python] Avoid calling invokes with dependencies on unknown resources
  [#18141](https://github.com/pulumi/pulumi/pull/18141)


### Miscellaneous

- [programgen/java] Bump Java SDK dependency version so that `package gen-sdk` emits buildable code
  [#18130](https://github.com/pulumi/pulumi/pull/18130)

- [sdk/python] Switch to pyproject.toml + uv
  [#18081](https://github.com/pulumi/pulumi/pull/18081)

- [sdk/python] Move mypy configuration into pyproject.toml
  [#18118](https://github.com/pulumi/pulumi/pull/18118)

- [sdk/python] Move pyright configuration into pyproject.toml
  [#18116](https://github.com/pulumi/pulumi/pull/18116)

- [sdk/python] Move ruff configuration into pyproject.toml
  [#18117](https://github.com/pulumi/pulumi/pull/18117)

## 3.144.1 (2024-12-20)


### Bug Fixes

- [sdk/nodejs] Reverts #18041

## 3.144.0 (2024-12-20)


### Features

- [engine] Warn if `refresh` or `destroy` use older parameterized packages
  [#18029](https://github.com/pulumi/pulumi/pull/18029)

- [sdk/dotnet] Update dotnet to 3.71.1
  [#18084](https://github.com/pulumi/pulumi/pull/18084)

- [auto/go] Add ConfigFile to GetConfig and SetConfig operations, add GetAllConfigWithOptions to extend GetAllConfig
  [#17939](https://github.com/pulumi/pulumi/pull/17939)

- [cli/plugin] Log plugin unstructured output to debug instead of info
  [#17943](https://github.com/pulumi/pulumi/pull/17943)

- [sdk/yaml] Update pulumi-yaml to 1.13.0
  [#18077](https://github.com/pulumi/pulumi/pull/18077)


### Bug Fixes

- [backend/diy] Retry deletes of lock files if they fail
  [#18059](https://github.com/pulumi/pulumi/pull/18059)

- [auto/go] Fix potential race condition when using automation API
  [#18044](https://github.com/pulumi/pulumi/pull/18044)

- [auto/go] Fix "debug" flag in automation api
  [#18071](https://github.com/pulumi/pulumi/pull/18071)

- [cli/install] Avoid unnecessary Node.js installations
  [#18041](https://github.com/pulumi/pulumi/pull/18041)

- [engine] Use package load v2 in loader server so it can include paramaterization
  [#18072](https://github.com/pulumi/pulumi/pull/18072)
  [#18021](https://github.com/pulumi/pulumi/pull/18021)

- [programgen/dotnet] Emit local dependencies in restore sources deterministically
  [#18026](https://github.com/pulumi/pulumi/pull/18026)

- [sdk/go] Ignore DependsOn for direct form invokes instead of raising an error
  [#18089](https://github.com/pulumi/pulumi/pull/18089)

- [sdk/nodejs] Respect the noCheck option from tsconfig.json
  [#18067](https://github.com/pulumi/pulumi/pull/18067)

- [sdk/nodejs] Gracefully handle errors that don't implement toString
  [#18080](https://github.com/pulumi/pulumi/pull/18080)

- [sdk/python] Fix hang on error when using uv on Windows
  [#18054](https://github.com/pulumi/pulumi/pull/18054)

- [sdkgen/dotnet] Compute restore sources from local dependencies and referenced packages
  [#18042](https://github.com/pulumi/pulumi/pull/18042)


### Miscellaneous

- [sdkgen/go] Skip TestPackageAddGoParameterized
  [#18049](https://github.com/pulumi/pulumi/pull/18049)

## 3.143.0 (2024-12-12)


### Features

- [cli] Autonaming configuration in experimental mode
  [#17916](https://github.com/pulumi/pulumi/pull/17916)

- [cli] Suggest `state repair` as part of integrity panics
  [#17919](https://github.com/pulumi/pulumi/pull/17919)

- [engine] Add PULUMI_DEBUG_LANGUAGES much like PULUMI_DEBUG_PROVIDERS so we can attach debuggers to languages easily
  [#17821](https://github.com/pulumi/pulumi/pull/17821)

- [engine] Warn if `refresh` or `destroy` use older plugins
  [#12196](https://github.com/pulumi/pulumi/pull/12196)

- [protobuf] Add `Handshake` to the provider protocol
  [#17819](https://github.com/pulumi/pulumi/pull/17819)

- [sdk/dotnet] Upgrade pulumi-dotnet to 3.71.0
  [#17937](https://github.com/pulumi/pulumi/pull/17937)

- [sdkgen/dotnet] Codegen for .NET InvokeOutputOptions
  [#17890](https://github.com/pulumi/pulumi/pull/17890)

- [programgen/{dotnet,nodejs,python}] Emit deferred outputs for mutually dependant components
  [#17859](https://github.com/pulumi/pulumi/pull/17859)

- [sdk/go] Allow specifying dependencies for output invokes. Go code generation for Output form invokes will use the new `Context.InvokeOutput` method.
  [#17791](https://github.com/pulumi/pulumi/pull/17791)

- [sdk/nodejs] Add getSchema to Provider interface
  [#17950](https://github.com/pulumi/pulumi/pull/17950)

- [sdk/{nodejs,python}] Update Python and NodeJS to use the new GetRequiredPackage functionality
  [#17910](https://github.com/pulumi/pulumi/pull/17910)

- [cli/package] Automatically set up package dependencies when adding a package when possible
  [#17815](https://github.com/pulumi/pulumi/pull/17815)

- [sdk/python] Drop Python 3.8 support
  [#17883](https://github.com/pulumi/pulumi/pull/17883)


### Bug Fixes

- [backend/diy] Show a more correct URL for lock files in error messages
  [#17961](https://github.com/pulumi/pulumi/pull/17961)

- [sdk/go] Inherit `protect` from `parent`s in the Go SDK
  [#17936](https://github.com/pulumi/pulumi/pull/17936)

- [sdk/go] Fix a `defer` leak when writing memory profiles
  [#17581](https://github.com/pulumi/pulumi/pull/17581)

- [sdk/go] Return when rejecting the InvokeOutput output on error
  [#18010](https://github.com/pulumi/pulumi/pull/18010)

- [sdkgen/go] Fix writing of go.mod files for parameterized packages
  [#17923](https://github.com/pulumi/pulumi/pull/17923)

- [auto/{go,nodejs,python}] Expose `whoami` token information in automation API types
  [#17735](https://github.com/pulumi/pulumi/pull/17735)

- [cli/install] Don't recreate virtualenvs when using venv
  [#17892](https://github.com/pulumi/pulumi/pull/17892)

- [auto/nodejs] Don't hang indefinitely on failed inputs
  [#17899](https://github.com/pulumi/pulumi/pull/17899)

- [auto/python] Catch BaseException in automation API server
  [#17909](https://github.com/pulumi/pulumi/pull/17909)

- [sdk/nodejs] Throw from `output()` on circular structures
  [#17852](https://github.com/pulumi/pulumi/pull/17852)

- [sdkgen/{nodejs,python}] Bump the minimum SDK version to 3.142.0
  [#17997](https://github.com/pulumi/pulumi/pull/17997)


### Miscellaneous

- [pkg] Upgrade pulumi-java to v0.19.0
  [#18014](https://github.com/pulumi/pulumi/pull/18014)

- [sdk/python] Switch to ruff for linting and formatting
  [#17882](https://github.com/pulumi/pulumi/pull/17882)

- [sdkgen] Include parameterization details in pulumi-plugin.json
  [#17867](https://github.com/pulumi/pulumi/pull/17867)

## 3.142.0 (2024-11-26)


### Features

- [cli] Reduce binary size by stripping debug information
  [#17868](https://github.com/pulumi/pulumi/pull/17868)

- [sdk/go] Add OutputWithDependencies
  [#17856](https://github.com/pulumi/pulumi/pull/17856)

- [sdk/java] Bump pulumi-java to 0.18.0


### Bug Fixes

- [cli] Fix login --interactive when no accounts are in the credentials file
  [#17860](https://github.com/pulumi/pulumi/pull/17860)

- [cli/new] Fix new to work with local template directories again
  [#17866](https://github.com/pulumi/pulumi/pull/17866)

- [sdkgen/dotnet] Fix parameterized packages to have version.txt
  [#17851](https://github.com/pulumi/pulumi/pull/17851)

- [sdk/python] uv toolchain: preserve env-vars when executing uv command
  [#17849](https://github.com/pulumi/pulumi/pull/17849)

## 3.141.0 (2024-11-22)


### Features

- [sdk/dotnet] Update dotnet to 3.69.0
  [#17828](https://github.com/pulumi/pulumi/pull/17828)

- [cli/new] Allow URLs without a scheme for downloading templates
  [#17824](https://github.com/pulumi/pulumi/pull/17824)

- [sdk/nodejs] Allow specifiying additional dependencies for output invokes
  [#17632](https://github.com/pulumi/pulumi/pull/17632)

- [sdk/{nodejs,python}] Implement deferred output for nodejs and python
  [#17793](https://github.com/pulumi/pulumi/pull/17793)

- [sdk/python] Allow specifiying dependencies for output invokes
  [#17751](https://github.com/pulumi/pulumi/pull/17751)

- [sdk/yaml] Update yaml to 1.12.0
  [#17811](https://github.com/pulumi/pulumi/pull/17811)


### Bug Fixes

- [engine] Send the same program arguments to shimless and binary plugins
  [#17833](https://github.com/pulumi/pulumi/pull/17833)

- [auto/go] Work around a race where the summary event in the automation API sometimes cannot be found
  [#17825](https://github.com/pulumi/pulumi/pull/17825)

- [sdk/nodejs] Fix mocks when multiple versions of @pulumi/pulumi are loaded in a project
  [#17769](https://github.com/pulumi/pulumi/pull/17769)


### Miscellaneous

- [sdk/go] Split public and internal representation of InvokeOptions
  [#17818](https://github.com/pulumi/pulumi/pull/17818)

## 3.140.0 (2024-11-19)


### Features

- [pkg] Reject schemas with duplicate paths across resources and functions
  [#17797](https://github.com/pulumi/pulumi/pull/17797)

- [auto/go] Add --config-file functionality to Go Automation API preview, update, refresh, and destroy
  [#17774](https://github.com/pulumi/pulumi/pull/17774)


### Bug Fixes

- [cli/plugin] Workaround for escape codes in output from .NET 9
  [#17783](https://github.com/pulumi/pulumi/pull/17783)

- [sdk/python] Fix merging InvokeOptions.version
  [#17750](https://github.com/pulumi/pulumi/pull/17750)

## 3.139.0 (2024-11-14)


### Features

- [pkg] Allow generating docs in parallel
  [#17711](https://github.com/pulumi/pulumi/pull/17711)

- [programgen] Allow specifying mutually dependant components in PCL

- [programgen/{dotnet,go,nodejs,python}] Support generating invokes options from PCL for invokes
  [#17696](https://github.com/pulumi/pulumi/pull/17696)

- [sdk/nodejs] Allow accessing configuration in Node.js dynamic providers
  [#17697](https://github.com/pulumi/pulumi/pull/17697)

- [sdk/nodejs] Implement RunPlugin for the NodeJS language runtime
  [#17724](https://github.com/pulumi/pulumi/pull/17724)

- [sdk/nodejs] Support parameterization for TypeScript providers
  [#17738](https://github.com/pulumi/pulumi/pull/17738)

- [sdk/python] Add Uv as a Python toolchain
  [#17609](https://github.com/pulumi/pulumi/pull/17609)

- [sdk/python] Allow accessing configuration in Python dynamic providers
  [#17673](https://github.com/pulumi/pulumi/pull/17673)


### Bug Fixes

- [engine] Make plugin downloads/installation cancellable
  [#17621](https://github.com/pulumi/pulumi/pull/17621)

- [engine] Fix frequent retries on 403 errors when the update token expires
  [#17714](https://github.com/pulumi/pulumi/pull/17714)

- [engine] Don't copy deleted dependencies of untargeted resources
  [#17743](https://github.com/pulumi/pulumi/pull/17743)

- [engine] Support renaming providers in targeted operations
  [#17746](https://github.com/pulumi/pulumi/pull/17746)

- [engine] Pass correct working directory to RunPlugin
  [#17763](https://github.com/pulumi/pulumi/pull/17763)

- [programgen] Allow PCL function element to take a dynamic expression as input in non-strict mode
  [#17587](https://github.com/pulumi/pulumi/pull/17587)

- [sdk/nodejs] Fix pnpm pack for pnpm@9.13
  [#17766](https://github.com/pulumi/pulumi/pull/17766)

- [sdk/python] Log a message about deleting requirements.txt when converting to using Poetry
  [#17716](https://github.com/pulumi/pulumi/pull/17716)

- [sdk/python] Fix an exception in automation api when reading `whoami` results.
  [#17770](https://github.com/pulumi/pulumi/pull/17770)


### Miscellaneous

- [sdk/dotnet] Run tests with .NET 9.0
  [#17768](https://github.com/pulumi/pulumi/pull/17768)

## 3.138.0 (2024-11-06)


### Features

- [backend/diy] Keep computer awake while an update is running
  [#17699](https://github.com/pulumi/pulumi/pull/17699)

- [backend/service] Keep computer awake while an update is running
  [#17699](https://github.com/pulumi/pulumi/pull/17699)
  [#17675](https://github.com/pulumi/pulumi/pull/17675)

- [cli] Add interactive account selection to pulumi login command
  [#17618](https://github.com/pulumi/pulumi/pull/17618)

- [cli/display] Colorize selected stack when listing
  [#17606](https://github.com/pulumi/pulumi/pull/17606)

- [engine] Persist metadata about snapshot integrity errors
  [#17291](https://github.com/pulumi/pulumi/pull/17291)

- [programgen] Implement package descriptor blocks in PCL to load parameterized packages
  [#17589](https://github.com/pulumi/pulumi/pull/17589)

- [sdk/nodejs] Support Node.js 23
  [#17639](https://github.com/pulumi/pulumi/pull/17639)


### Bug Fixes

- [docs] Fix spacing and formatting of `stack init` command's long doc
  [#17534](https://github.com/pulumi/pulumi/pull/17534)

- [engine] Spot skipped-create dependencies even when inputs don't change
  [#17633](https://github.com/pulumi/pulumi/pull/17633)

- [engine] Normalize URNs in `DeletedWith` references
  [#17666](https://github.com/pulumi/pulumi/pull/17666)

- [engine] Disable the enviromental GITHUB_TOKEN on 403 responses
  [#17671](https://github.com/pulumi/pulumi/pull/17671)

- [sdk/go] Overwrite directories in workspace.CopyTemplateFiles when called with force=true
  [#17695](https://github.com/pulumi/pulumi/pull/17695)

- [sdk/python] Add additional debug information to `ValueError` and `AssertionError`
  [#17577](https://github.com/pulumi/pulumi/pull/17577)


### Miscellaneous

- [docs] Update function comments to remove outdated DIY backend note
  [#17563](https://github.com/pulumi/pulumi/pull/17563)

- [yaml] Update YAML to 1.11.2
  [#17637](https://github.com/pulumi/pulumi/pull/17637)

## 3.137.0 (2024-10-17)


### Features

- [cli] Allow memory profile to be written in the background, so it's available in case of crash
  [#17461](https://github.com/pulumi/pulumi/pull/17461)

- [sdk/go] Enable better error messsages to be returned from provider construct failures
  [#17464](https://github.com/pulumi/pulumi/pull/17464)

- [sdk/python] Enable better error messsages to be returned from provider construct failures
  [#17429](https://github.com/pulumi/pulumi/pull/17429)

- [sdk/python] Support Python 3.13
  [#17520](https://github.com/pulumi/pulumi/pull/17520)


### Bug Fixes

- [engine] Fix token expired errors due to network issues
  [#17519](https://github.com/pulumi/pulumi/pull/17519)

- [pkg] Don't publish test code in `pkg/codegen`
  [#17517](https://github.com/pulumi/pulumi/pull/17517)

- [programgen] Detect and error on binding component nodes in PCL programs that self-reference their source
  [#17538](https://github.com/pulumi/pulumi/pull/17538)

- [programgen] Fix PCL bind error "cannot iterate over a value of type number" when conditionals are used in range expressions
  [#17569](https://github.com/pulumi/pulumi/pull/17569)

- [yaml] Allow `pulumi package add` for YAML projects
  [#17560](https://github.com/pulumi/pulumi/pull/17560)

- [sdk/go] Improve error message when credentials file invalid
  [#17541](https://github.com/pulumi/pulumi/pull/17541)

- [programgen/python] Fix preserving map keys in python programgen
  [#17350](https://github.com/pulumi/pulumi/pull/17350)


### Miscellaneous

- [yaml] Update YAML to 1.11.1
  [#17540](https://github.com/pulumi/pulumi/pull/17540)

## 3.136.1 (2024-10-08)


### Miscellaneous

- [sdkgen/{nodejs,python}] Bump minimum required SDK version to v3.136.0
  [#17501](https://github.com/pulumi/pulumi/pull/17501)

## 3.136.0 (2024-10-07)


### Features

- [cli/engine] Allow cancelling operations with SIGTERM
  [#17467](https://github.com/pulumi/pulumi/pull/17467)

- [cli/state] Introduce the `state repair` command
  [#17445](https://github.com/pulumi/pulumi/pull/17445)


### Bug Fixes

- [cli/display] Hide --show-secrets with --save-plan
  [#17444](https://github.com/pulumi/pulumi/pull/17444)

- [sdk/nodejs] Maintain secretness and input dependencies of output invokes
  [#17479](https://github.com/pulumi/pulumi/pull/17479)

- [sdk/python] Send plain values to the engine in output invokes and keep track of input dependencies and secrets
  [#17460](https://github.com/pulumi/pulumi/pull/17460)

- [sdk/python] Handle nested structures properly when unwrapping secrets from invoke inputs
  [#17482](https://github.com/pulumi/pulumi/pull/17482)

- [sdk/python] Significantly reduce the number of debug log calls
  [#17489](https://github.com/pulumi/pulumi/pull/17489)

- [sdk/python] Target Python 3.8 for linting SDK
  [#17495](https://github.com/pulumi/pulumi/pull/17495)


### Miscellaneous

- [sdk/nodejs] Exclude tests from the nodejs npm package
  [#17488](https://github.com/pulumi/pulumi/pull/17488)

- [sdk/python] Update python grpcio to 1.66.2
  [#17487](https://github.com/pulumi/pulumi/pull/17487)

## 3.135.1 (2024-10-04)


### Features

- [sdk/nodejs] Enable better error messsages to be returned from provider construct failures
  [#17325](https://github.com/pulumi/pulumi/pull/17325)


### Bug Fixes

- [auto] Fix regression in automation API for deployments where events for a Pulumi operation are not received
  [#17334](https://github.com/pulumi/pulumi/pull/17334)

- [cli/new] Respect existing stack configuration when initialising secret managers
  [#17465](https://github.com/pulumi/pulumi/pull/17465)

- [sdk/yaml] Fix pulumi config set behaviour to append to end of file
  [#17452](https://github.com/pulumi/pulumi/pull/17452)

## 3.135.0 (2024-10-01)


### Features

- [backend/{diy,service}] Send secrets managers as initial state when creating stacks
  [#17387](https://github.com/pulumi/pulumi/pull/17387)

- [sdk/python] Search upwards for pyproject.toml when using Poetry
  [#17388](https://github.com/pulumi/pulumi/pull/17388)


### Bug Fixes

- [cli/config] Improve usage string for config env add/rm commands
  [#17407](https://github.com/pulumi/pulumi/pull/17407)

- [cli/new] Check zipped templates for `Pulumi.yaml` files
  [#17437](https://github.com/pulumi/pulumi/pull/17437)

- [engine] Disable the enviromental GITHUB_TOKEN on 401 responses
  [#17351](https://github.com/pulumi/pulumi/pull/17351)

- [engine] Fix a panic when multiple component provider construct calls fail
  [#17439](https://github.com/pulumi/pulumi/pull/17439)

- [sdkgen/go] Fix nested string map map map properties
  [#17417](https://github.com/pulumi/pulumi/pull/17417)

- [sdk/nodejs] Fix dependency installation for nodejs projects with a main property
  [#17391](https://github.com/pulumi/pulumi/pull/17391)

- [sdk/python] Add missing package_ref paramater to ProviderResource
  [#17432](https://github.com/pulumi/pulumi/pull/17432)


### Miscellaneous

- [sdkgen] Validate schema version is provided when package supports packing
  [#17420](https://github.com/pulumi/pulumi/pull/17420)

- [sdk/python] Replace asyncio.ensure_future with create_task
  [#17406](https://github.com/pulumi/pulumi/pull/17406)

- [sdkgen/{nodejs,python}] Bump minimum valid SDK version to v3.134.1 so that output-invokes work and maintain secrets
  [#17390](https://github.com/pulumi/pulumi/pull/17390)

## 3.134.1 (2024-09-25)


### Features

- [engine] Allow providers to return errors from construct and format them nicely
  [#17306](https://github.com/pulumi/pulumi/pull/17306)


### Bug Fixes

- [engine] Add input keys from diff during import step to warning and error message
  [#17312](https://github.com/pulumi/pulumi/pull/17312)

- [sdk/nodejs] Short-circuit output invokes if inputs contains unknowns
  [#17353](https://github.com/pulumi/pulumi/pull/17353)

- [sdk/python] Always unwrap value from InvokeResult in invoke_async
  [#17349](https://github.com/pulumi/pulumi/pull/17349)

## 3.134.0 (2024-09-23)


### Features

- [engine] Generated and matched aliases are written to debug logs
  [#17280](https://github.com/pulumi/pulumi/pull/17280)

- [cli/display] Show the count of unchanged resources
  [#17257](https://github.com/pulumi/pulumi/pull/17257)

- [auto/nodejs] Support an abort channel for gracefully canceling operations
  [#16783](https://github.com/pulumi/pulumi/pull/16783)

- [auto/{nodejs,python}] Support refresh consistently in up/preview/destroy
  [#17209](https://github.com/pulumi/pulumi/pull/17209)

- [cli/state] Support falling back to snapshot secret managers when PULUMI_FALLBACK_TO_STATE_SECRETS_MANAGER is set
  [#17236](https://github.com/pulumi/pulumi/pull/17236)

- [sdkgen/python] First-class output-versioned invokes that maintain secrets in Python
  [#17275](https://github.com/pulumi/pulumi/pull/17275)


### Bug Fixes

- [engine] Fix token expired errors due to network issues
  [#17127](https://github.com/pulumi/pulumi/pull/17127)

- [engine] Fix dependency traversal for untargeted skipped creates
  [#17340](https://github.com/pulumi/pulumi/pull/17340)

- [engine] Retry token refresh errors immediately
  [#17338](https://github.com/pulumi/pulumi/pull/17338)

- [cli/config] Fix help text for `config set` command
  [#17319](https://github.com/pulumi/pulumi/pull/17319)

- [sdk/nodejs] Allow 'pulumi about' in nodejs projects to resolve dependencies from package files by walking up the file tree
  [#17239](https://github.com/pulumi/pulumi/pull/17239)

- [sdkgen/python] Fully generate TypedDict input types by default
  [#17296](https://github.com/pulumi/pulumi/pull/17296)

- [sdkgen/python] Fix sdk-gen for parameterized providers
  [#17303](https://github.com/pulumi/pulumi/pull/17303)

- [sdkgen/python] Fix python defaulting to generating typed dicts for input types
  [#17322](https://github.com/pulumi/pulumi/pull/17322)


### Miscellaneous

- [yaml] Update YAML to 1.10.3
  [#17304](https://github.com/pulumi/pulumi/pull/17304)

- [sdkgen/nodejs] Bump valid nodejs version to v3.133 the one that contains invokeOutput and friends
  [#17316](https://github.com/pulumi/pulumi/pull/17316)

## 3.133.0 (2024-09-16)


### Features

- [cli] Add an `--attach-debugger` flag for pulumi preview and pulumi up, that makes pulumi attach a debugger to the running program and allows attaching to it
  [#17268](https://github.com/pulumi/pulumi/pull/17268)

- [auto/{nodejs,python}] Add StartDebuggingEvent to the automation API
  [#17221](https://github.com/pulumi/pulumi/pull/17221)

- [cli/package] Make --out optional within `pulumi package get-mapping`
  [#17227](https://github.com/pulumi/pulumi/pull/17227)

- [engine] Package references and parameterized providers are now considered stable and have a feature flag to report so
  [#17153](https://github.com/pulumi/pulumi/pull/17153)

- [pkg] Update pulumi-java to 0.16.1
  [#17263](https://github.com/pulumi/pulumi/pull/17263)

- [sdk/dotnet] Update dotnet to 3.67.1
  [#17262](https://github.com/pulumi/pulumi/pull/17262)

- [sdk/python] Add `debugpy` as a dependency to improve the debugging experience
  [#17253](https://github.com/pulumi/pulumi/pull/17253)

- [sdkgen/nodejs] Add first-class output-versioned invokes for NodeJS
  [#17237](https://github.com/pulumi/pulumi/pull/17237)


### Bug Fixes

- [sdk/nodejs] Fix closure serialization when using the Pulumi SDK inside anonymous functions
  [#17247](https://github.com/pulumi/pulumi/pull/17247)

## 3.132.0 (2024-09-11)


### Features

- [cli/state] Show the full set of delete commands necessary to remove resources from the source stack, if writing to it fails
  [#17205](https://github.com/pulumi/pulumi/pull/17205)

- [cli/state] Try to revert changes to destination stack if we are unable to save the source stack in state move
  [#17208](https://github.com/pulumi/pulumi/pull/17208)

- [engine] Send resource names and types in provider requests from the engine, in addition to the combined URN
  [#17177](https://github.com/pulumi/pulumi/pull/17177)

- [pkg] Add support for ESC Projects
  [#17226](https://github.com/pulumi/pulumi/pull/17226)

- [sdk/dotnet] Update dotnet to 3.67.0
  [#17223](https://github.com/pulumi/pulumi/pull/17223)

- [sdkgen/go] Allow output-versioned invokes to resolve and maintain secrets
  [#17132](https://github.com/pulumi/pulumi/pull/17132)


### Bug Fixes

- [cli] Recover from zero-byte `credentials.json` files
  [#17186](https://github.com/pulumi/pulumi/pull/17186)

- [cli] Using PULUMI_BACKEND_URL no longer updates credentials.json
  [#17199](https://github.com/pulumi/pulumi/pull/17199)

- [engine] Fix parameterized providers not downloading correctly when found from state
  [#17218](https://github.com/pulumi/pulumi/pull/17218)

- [cli/about] Fix language plugins always having unknown version in about
  [#17216](https://github.com/pulumi/pulumi/pull/17216)

- [cli/display] Fix deletes not being show in `refresh` when using json output
  [#16851](https://github.com/pulumi/pulumi/pull/16851)

- [cli/display] Hide unnecessary rows in non-interactive mode
  [#17188](https://github.com/pulumi/pulumi/pull/17188)

- [sdkgen/python] Correctly case Python package names in `package add` link instructions
  [#17178](https://github.com/pulumi/pulumi/pull/17178)

## 3.131.0 (2024-09-04)


### Features

- [cli] Include all engine events in the event-log
  [#17101](https://github.com/pulumi/pulumi/pull/17101)

- [pkg] Added `NewCachedLoader` for caching schema loads.
  [#17118](https://github.com/pulumi/pulumi/pull/17118)

- [yaml] Update yaml to v1.10
  [#17154](https://github.com/pulumi/pulumi/pull/17154)

- [auto/go] Include panic value in message for non-error panics
  [#17066](https://github.com/pulumi/pulumi/pull/17066)

- [auto/nodejs] Add LocalWorkspace.install method for Nodejs
  [#17134](https://github.com/pulumi/pulumi/pull/17134)

- [auto/python] Add LocalWorkspace.install method
  [#17086](https://github.com/pulumi/pulumi/pull/17086)

- [cli/{display,plugin}] Render download and install progress as part of system messages during Pulumi operations
  [#17019](https://github.com/pulumi/pulumi/pull/17019)

- [cli/state] Allow moving resources when there's already a provider with an identical URN in the destination stack, if the inputs match
  [#17076](https://github.com/pulumi/pulumi/pull/17076)

- [sdk/nodejs] Respect .node-version and .nvmrc files in `pulumi install`
  [#17060](https://github.com/pulumi/pulumi/pull/17060)


### Bug Fixes

- [engine] Propagate deleted parents of untargeted resources
  [#17117](https://github.com/pulumi/pulumi/pull/17117)

- [engine] Fix a snapshot integrity issue caused by deleteBeforeReplace and failed create operations
  [#17146](https://github.com/pulumi/pulumi/pull/17146)

- [engine] Fix panic with user specified plugin paths
  [#17141](https://github.com/pulumi/pulumi/pull/17141)

- [sdk] Use int32 in Go interfaces that map to protobufs using int32
  [#17068](https://github.com/pulumi/pulumi/pull/17068)

- [cli/display] Improve rendering of update diffs in some circumstances.
  [#17029](https://github.com/pulumi/pulumi/pull/17029)


### Miscellaneous

- [ci] Run CI with Go 1.22 and 1.23
  [#17137](https://github.com/pulumi/pulumi/pull/17137)

- [cli] Update go.mod to use 1.21
  [#17140](https://github.com/pulumi/pulumi/pull/17140)

- [pkg] Remove dependency on automation api in deployment settings tests
  [#17071](https://github.com/pulumi/pulumi/pull/17071)

- [sdk] Remove unused resource.NewUniqueHexV2
  [#17067](https://github.com/pulumi/pulumi/pull/17067)

## 3.130.0 (2024-08-23)


### Features

- [cli/display] Print panic banners for snapshot integrity errors
  [#17047](https://github.com/pulumi/pulumi/pull/17047)

- [auto/go] Add options to automation API Workspace.Install
  [#16888](https://github.com/pulumi/pulumi/pull/16888)

- [auto/go] Add Remote Automation API support for choosing a deployment runner pool.
  [#16991](https://github.com/pulumi/pulumi/pull/16991)

- [backend/service] Prefer `PULUMI_ACCESS_TOKEN` set in the environment over the one stored in the config when they don't match
  [#17051](https://github.com/pulumi/pulumi/pull/17051)
  [#16970](https://github.com/pulumi/pulumi/pull/16970)

- [engine] Allow provider to be unknown during preview
  [#16868](https://github.com/pulumi/pulumi/pull/16868)

- [programgen] Add an organization intrinsic to PCL
  [#16948](https://github.com/pulumi/pulumi/pull/16948)

- [cli/install] Add `--use-language-version-tools` flag to setup python version using pyenv during installation
  [#16855](https://github.com/pulumi/pulumi/pull/16855)

- [cli/package] Allow `pulumi package add` to work with arbitrary schema sources
  [#16989](https://github.com/pulumi/pulumi/pull/16989)


### Bug Fixes

- [auto] Fix panic in remote automation API
  [#16978](https://github.com/pulumi/pulumi/pull/16978)

- [cli] Show a better message when logging out with `--all`
  [#17051](https://github.com/pulumi/pulumi/pull/17051)
  [#16998](https://github.com/pulumi/pulumi/pull/16998)

- [cli/install] Fix installation of dependencies that do not specify a version (eg yaml)
  [#16981](https://github.com/pulumi/pulumi/pull/16981)

- [docs] Use `ComponentResourceOptions` for components
  [#16968](https://github.com/pulumi/pulumi/pull/16968)

- [docs] Show envvars for provider nested types
  [#17051](https://github.com/pulumi/pulumi/pull/17051)
  [#16984](https://github.com/pulumi/pulumi/pull/16984)

- [sdk/go] Unmarshal pointers correctly if destination type is any
  [#16914](https://github.com/pulumi/pulumi/pull/16914)

- [sdkgen/go] Use provided ImportBasePath for parameterized SDKs
  [#17036](https://github.com/pulumi/pulumi/pull/17036)

- [sdkgen/go] Update package add instructions for go
  [#17055](https://github.com/pulumi/pulumi/pull/17055)

- [sdk/nodejs] Fix type checking of `Output<Record<string, any>>`
  [#16959](https://github.com/pulumi/pulumi/pull/16959)

- [sdk/nodejs] Fix NodeJS OOM detection condition
  [#17045](https://github.com/pulumi/pulumi/pull/17045)

- [sdk/nodejs] Prevent double close on OOM detection channel
  [#17043](https://github.com/pulumi/pulumi/pull/17043)

- [sdkgen/nodejs] Set minimum version of core SDK when using parameterization
  [#17032](https://github.com/pulumi/pulumi/pull/17032)

- [sdk/python] Fix the type of `StackReference.outputs` to be `Dict[str, any]`
  [#16956](https://github.com/pulumi/pulumi/pull/16956)


### Miscellaneous

- [cli] Warn that query is planned to be removed
  [#16963](https://github.com/pulumi/pulumi/pull/16963)

- [programgen] Improve the error message for an invalid method name
  [#17026](https://github.com/pulumi/pulumi/pull/17026)

## 3.129.0 (2024-08-12)


### Features

- [cli/package] Add the `pulumi package add` command for installing packages and SDKs
  [#16923](https://github.com/pulumi/pulumi/pull/16923)

- [sdkgen/dotnet] Support parameterized .NET provider SDKs
  [#16912](https://github.com/pulumi/pulumi/pull/16912)

- [sdk/nodejs] Add parameterization support for read in nodejs
  [#16913](https://github.com/pulumi/pulumi/pull/16913)

- [sdk/python] Add parameterization support for call & read in python
  [#16915](https://github.com/pulumi/pulumi/pull/16915)

- [sdk/yaml] Update pulumi-yaml to 1.9.2
  [#16925](https://github.com/pulumi/pulumi/pull/16925)

- [sdkgen/go] Go SDKs will default the import path based on the publisher and repository schema fields
  [#16899](https://github.com/pulumi/pulumi/pull/16899)

- [sdkgen/nodejs] Add parameterized provider support for Nodejs SDK
  [#16901](https://github.com/pulumi/pulumi/pull/16901)


### Bug Fixes

- [programgen/python] Fix generated apply calls with `pulumi.all`
  [#16941](https://github.com/pulumi/pulumi/pull/16941)

- [sdk/go] NewPropertyMapFromMap will flow PropertyValues through it, rather than dropping them
  [#16894](https://github.com/pulumi/pulumi/pull/16894)

- [sdk/nodejs] Pass through pluginDownloadURL in invokes
  [#16917](https://github.com/pulumi/pulumi/pull/16917)


### Miscellaneous

- [pkg] Upgrade pulumi-java to v0.13.0
  [#16882](https://github.com/pulumi/pulumi/pull/16882)

## 3.128.0 (2024-08-05)


### Features

- [auto/go] Add install command to workspace
  [#16782](https://github.com/pulumi/pulumi/pull/16782)

- [auto/go] Add support for `pulumi destroy --preview-only`
  [#16839](https://github.com/pulumi/pulumi/pull/16839)

- [programgen/go] Use `pulumi.Sprintf(...)` instead of `pulumi.String(fmt.Sprintf(...))` in Go program generation
  [#16852](https://github.com/pulumi/pulumi/pull/16852)

- [cli/plugin] Enable overriding plugin download URLs for air-gapped environments with an environment variable
  [#16648](https://github.com/pulumi/pulumi/pull/16648)

- [sdk/python] Allow Python dynamic providers to capture secrets
  [#15864](https://github.com/pulumi/pulumi/pull/15864)


### Bug Fixes

- [engine] Separate provider internal from provider user config. This allows providers to use a config key like "pluginDownloadURL" which previously would have conflicted with the engine's internal state. It also allows the engine to add new internal state fields without concern for clashing with existing or future provider config keys.
  [#16837](https://github.com/pulumi/pulumi/pull/16837)

- [cli/state] Fix moving resources with secrets when the destination stack has no secrets manager defined
  [#16844](https://github.com/pulumi/pulumi/pull/16844)

- [cli/state] Include the stack name in the passhprase prompt in state move
  [#16861](https://github.com/pulumi/pulumi/pull/16861)

- [sdk/nodejs] Fix resource reference serialization when multiple copies of @pulumi/pulumi are present
  [#13240](https://github.com/pulumi/pulumi/pull/13240)

- [sdk/nodejs] Don't search upwards for policy packs when determining required plugins
  [#16865](https://github.com/pulumi/pulumi/pull/16865)

- [sdk/python] Fix missing overloads to config getters
  [#16878](https://github.com/pulumi/pulumi/pull/16878)

- [sdkgen/{go,nodejs,python}] Fix generation of nested plain input types.
  [#16812](https://github.com/pulumi/pulumi/pull/16812)


### Miscellaneous

- [sdkgen/python] Link to Python docs about input types
  [#16763](https://github.com/pulumi/pulumi/pull/16763)

## 3.127.0 (2024-07-25)


### Features

- [auto/go] Implement Stack.ImportResources() for batch importing resources into a stack via the automation API
  [#16721](https://github.com/pulumi/pulumi/pull/16721)

- [cli/new] Make prompt capitalization consistent
  [#16747](https://github.com/pulumi/pulumi/pull/16747)

- [auto/nodejs] Implement Stack.import() in automation API to specify and import resources into a stack
  [#16615](https://github.com/pulumi/pulumi/pull/16615)

- [auto/python] Implement Stack.import_resources() for batch importing resources into a stack
  [#16668](https://github.com/pulumi/pulumi/pull/16668)

- [sdk/python] Provide stricter types for config.get_XXX when a default is provided
  [#16768](https://github.com/pulumi/pulumi/pull/16768)

- [sdkgen/python] Generate TypedDict input types by default
  [#16704](https://github.com/pulumi/pulumi/pull/16704)


### Bug Fixes

- [cli/import] Fix undefined variable errors in code generation when imported resources use a parent or provider
  [#16786](https://github.com/pulumi/pulumi/pull/16786)

- [cli/state] Always show the fully qualified stack name when moving resources
  [#16767](https://github.com/pulumi/pulumi/pull/16767)

- [cli/state] Fix calculation of the resources that are remaining in the source stack
  [#16774](https://github.com/pulumi/pulumi/pull/16774)

- [cli/state] Fix the dependency information in the state move command
  [#16765](https://github.com/pulumi/pulumi/pull/16765)

- [cli/state] Improve how moving the root stack is handled in `pulumi state move`
  [#16779](https://github.com/pulumi/pulumi/pull/16779)

- [sdk/nodejs] Detect possible OOM errors when nodejs crashes
  [#16700](https://github.com/pulumi/pulumi/pull/16700)

- [sdk/nodejs] Ensure no output is lost for nodejs commands when stdout is slow
  [#16700](https://github.com/pulumi/pulumi/pull/16700)

## 3.126.0 (2024-07-22)


### Features

- [cli] Add support for `DeletedWith` to `pulumi convert`
  [#12011](https://github.com/pulumi/pulumi/pull/12011)

- [cli] Allow specifying project names when converting with `pulumi convert --name`
  [#16708](https://github.com/pulumi/pulumi/pull/16708)

- [sdk/python] Add support for invoke stack transforms
  [#16701](https://github.com/pulumi/pulumi/pull/16701)


### Bug Fixes

- [cli] Avoid duplicate error output in some cases
  [#16706](https://github.com/pulumi/pulumi/pull/16706)

- [cli] Avoid duplicate error: prefix with `--expect-no-changes`
  [#16705](https://github.com/pulumi/pulumi/pull/16705)

- [engine] Fix integrity issues in `up --continue-on-error` with changed dependencies
  [#16733](https://github.com/pulumi/pulumi/pull/16733)

- [engine] Fix panics due to different length `ignoreChanges` arrays
  [#16742](https://github.com/pulumi/pulumi/pull/16742)

- [cli/state] Disallow provider moves in the `state move` command
  [#16722](https://github.com/pulumi/pulumi/pull/16722)

- [cli/state] Improve readability of the resources to be moved output of the state move command
  [#16723](https://github.com/pulumi/pulumi/pull/16723)

- [cli/state] Allow a provider with the same URN and ID to already be in the snapshot
  [#16737](https://github.com/pulumi/pulumi/pull/16737)

- [cli/state] Reparent providers correctly in state move
  [#16735](https://github.com/pulumi/pulumi/pull/16735)

- [programgen/go] Fix emiting literal values as stack outputs
  [#16728](https://github.com/pulumi/pulumi/pull/16728)

- [sdk/go] Set Parameterize.Value in plugin.Provider
  [#16726](https://github.com/pulumi/pulumi/pull/16726)

- [sdk/python] Exclude `pulumi_policy` from plugin determination
  [#16727](https://github.com/pulumi/pulumi/pull/16727)

## 3.125.0 (2024-07-18)


### Features

- [sdk/go] Add support for invoke stack transforms
  [#16617](https://github.com/pulumi/pulumi/pull/16617)

- [sdk/{go,nodejs,python}] Support `--remove` for `destroy` in the Go, NodeJS and Python Automation API SDKs
  [#16674](https://github.com/pulumi/pulumi/pull/16674)

- [sdk/nodejs] Add support for invoke stack transforms
  [#16688](https://github.com/pulumi/pulumi/pull/16688)

- [sdkgen/go] Default importBasePath to a pulumi github base path
  [#16664](https://github.com/pulumi/pulumi/pull/16664)


### Bug Fixes

- [engine] Fix snapshot integrity problems when `Delete`s fail in delete-before-replace chains
  [#16699](https://github.com/pulumi/pulumi/pull/16699)

- [cli/about] Fix a panic for some token types returned from the service.
  [#16710](https://github.com/pulumi/pulumi/pull/16710)

- [sdk/go] Disallow OutputState from being deepcopied
  [#16690](https://github.com/pulumi/pulumi/pull/16690)

- [cli/new] Fix incorrect caching of git auth method in error cases
  [#16652](https://github.com/pulumi/pulumi/pull/16652)

- [cli/state] Fix panic in state move when either the source or destination stack are empty
  [#16676](https://github.com/pulumi/pulumi/pull/16676)

- [cli/state] Fix resources to be moved not being shown in `pulumi state move`
  [#16672](https://github.com/pulumi/pulumi/pull/16672)

- [cli/state] Warn when an argument matches no URN in the source snapshot and error out when no resources are being moved in `pulumi state move`
  [#16673](https://github.com/pulumi/pulumi/pull/16673)

- [pkg/testing] Clean up PULUMI_HOME after program test
  [#16663](https://github.com/pulumi/pulumi/pull/16663)

- [sdk/nodejs] Fix lookup for pulumi run script when using Volta to manage nodejs
  [#16649](https://github.com/pulumi/pulumi/pull/16649)

- [sdk/nodejs] Pin node to 22.4.x to workaround breakage
  [#16709](https://github.com/pulumi/pulumi/pull/16709)

- [sdk/python] Fix YAML serialization of project settings in the Python Automation API
  [#16660](https://github.com/pulumi/pulumi/pull/16660)

- [sdk/python] Use python names for dictionary literals when inside a typed dictionary input
  [#16658](https://github.com/pulumi/pulumi/pull/16658)

- [sdk/python] Don't use indentation in converted pyproject.toml files
  [#16678](https://github.com/pulumi/pulumi/pull/16678)

- [sdk/python] Fix a RecursionError with deeply nested ComponentResources
  [#16669](https://github.com/pulumi/pulumi/pull/16669)

- [sdk/python] Validate that we have Poetry >= 1.8.0
  [#16683](https://github.com/pulumi/pulumi/pull/16683)

## 3.124.0 (2024-07-12)


### Features

- [cli/state] Introduce a state move command that can be used to move resources between stacks/projects
  [#16630](https://github.com/pulumi/pulumi/pull/16630)


### Bug Fixes

- [engine] Fix an issue where `pulumi up --continue-on-error` could result in a snapshot integrity failure

- [yaml] Fixes using StackReference outputs of types other than 'string' in Pulumi YAML
  [#16636](https://github.com/pulumi/pulumi/pull/16636)

- [cli/new] Install policy or project dependencies based on nearest configuration file

- [sdk/nodejs] Don't count plugins from a nested policy pack in GetRequiredPlugins
  [#16632](https://github.com/pulumi/pulumi/pull/16632)

- [sdk/nodejs] Revert the implementation of `dependsOn` for invokes in the NodeJS SDK

## 3.123.0 (2024-07-10)


### Features

- [docs] Add ability to constrain supported languages of resource and function overlays
  [#16579](https://github.com/pulumi/pulumi/pull/16579)

- [engine] Guess references to properties 'name' and 'arn' between dependant resources during import
  [#16234](https://github.com/pulumi/pulumi/pull/16234)

- [sdk/nodejs] Add `dependsOn` to `InvokeOptions` in the NodeJS SDK
  [#16560](https://github.com/pulumi/pulumi/pull/16560)


### Bug Fixes

- [cli/new] Use default values for language specific prompts when using --yes
  [#16595](https://github.com/pulumi/pulumi/pull/16595)

- [docs] Fix generating constructor syntax examples for kubernetes
  [#16574](https://github.com/pulumi/pulumi/pull/16574)

- [docs] Fix generating constructor syntax examples in Go for package awsx
  [#16583](https://github.com/pulumi/pulumi/pull/16583)

- [backend/service] Retry POST requests that time out during handshake timeouts
  [#16576](https://github.com/pulumi/pulumi/pull/16576)

- [engine] Avoid computing refresh `Diff`s for external resources
  [#16544](https://github.com/pulumi/pulumi/pull/16544)

- [engine] Fix program hanging when the import resource option is used and the inputs don't match
  [#16572](https://github.com/pulumi/pulumi/pull/16572)

- [programgen/go] Do not emit index module for resources without a schema
  [#16588](https://github.com/pulumi/pulumi/pull/16588)

- [sdk/go] Fix out-of-range panic when sanitizing PATH env var
  [#16575](https://github.com/pulumi/pulumi/pull/16575)

- [sdk/nodejs] Fix creating a closure with object getters and setters
  [#16568](https://github.com/pulumi/pulumi/pull/16568)

- [programgen/python] Fix Python program generation for remote assets
  [#16556](https://github.com/pulumi/pulumi/pull/16556)


### Miscellaneous

- [ci] Use latest patch version of Go in CI
  [#16609](https://github.com/pulumi/pulumi/pull/16609)

- [sdk/nodejs] Bump `@opentelemetry` packages in the NodeJS SDK
  [#16558](https://github.com/pulumi/pulumi/pull/16558)

## 3.122.0 (2024-07-01)


### Features

- [cli] Set the --continue-on-error flag with PULUMI_CONTINUE_ON_ERROR environment variable
  [#16442](https://github.com/pulumi/pulumi/pull/16442)

- [sdk/nodejs] Parallelize Construct and Call calls in the Node.js SDK
  [#16428](https://github.com/pulumi/pulumi/pull/16428)

- [sdk/python] Support `--exclude-protected` for `destroy` in the Python automation SDK
  [#16457](https://github.com/pulumi/pulumi/pull/16457)


### Bug Fixes

- [auto] Protect access to transport.UnsupportedCapabilities inside repo.FetchContext
  [#16517](https://github.com/pulumi/pulumi/pull/16517)

- [cli] Disable default Cobra completions in the CLI
  [#16540](https://github.com/pulumi/pulumi/pull/16540)

- [engine] Fix an issue with asset archives not working with paths outside the working directory.
  [#16455](https://github.com/pulumi/pulumi/pull/16455)

- [engine] Don't re-delete resources that are marked as `pendingReplacement`
  [#16510](https://github.com/pulumi/pulumi/pull/16510)

- [cli/display] Print a fully qualified stack name on `pulumi stack --show-name --fully-qualify-stack-names`
  [#16453](https://github.com/pulumi/pulumi/pull/16453)

- [cli/display] Display `[retain]` in all cases of delete retention
  [#16506](https://github.com/pulumi/pulumi/pull/16506)

- [sdkgen/dotnet] Bump the default version range for the referenced Pulumi package to a version that supports Config.GetDouble
  [#16483](https://github.com/pulumi/pulumi/pull/16483)

- [cli/new] Add not-found markers to missing executables for packagemanagers
  [#16488](https://github.com/pulumi/pulumi/pull/16488)

- [sdk/go] Fix concurrent map write when registering transform callbacks
  [#16444](https://github.com/pulumi/pulumi/pull/16444)

- [sdk/nodejs] Fix race condition when registering stack transforms
  [#16443](https://github.com/pulumi/pulumi/pull/16443)

- [sdk/nodejs] Fix Construct and Call calls in the Node.js SDK sharing state
  [#16487](https://github.com/pulumi/pulumi/pull/16487)

- [sdk/nodejs] Fix non-blocking stdout/err with nodejs
  [#16504](https://github.com/pulumi/pulumi/pull/16504)

- [sdk/{nodejs,python}] Display an actionable error message when dependency installation fails
  [#16489](https://github.com/pulumi/pulumi/pull/16489)

- [sdk/python] Wait for pending tasks before shutting down python programs.
  [#16505](https://github.com/pulumi/pulumi/pull/16505)

- [sdk/python] Provide installation instructions for the python typechecker
  [#16539](https://github.com/pulumi/pulumi/pull/16539)


### Miscellaneous

- [sdk/nodejs] Migrate from Rome to Biome
  [#16456](https://github.com/pulumi/pulumi/pull/16456)

## 3.121.0 (2024-06-22)


### Features

- [cli/install] Make pulumi install work for policy packs
  [#16438](https://github.com/pulumi/pulumi/pull/16438)

- [engine] Resolve provider in the engine before passing it to transforms
  [#16409](https://github.com/pulumi/pulumi/pull/16409)

- [sdk/go] Suggest valid attributes with similar names to unrecognised ones when validating project definitions
  [#16097](https://github.com/pulumi/pulumi/pull/16097)

- [cli/new] Allow passing runtime options as args in pulumi new
  [#16346](https://github.com/pulumi/pulumi/pull/16346)

- [cli/new] Query language runtime for options during “pulumi new”
  [#16346](https://github.com/pulumi/pulumi/pull/16346)

- [cli/new] Add packagemanager prompt to pulumi new for nodejs
  [#16417](https://github.com/pulumi/pulumi/pull/16417)

- [sdk/nodejs] Detect pnpm workspaces when running pulumi install
  [#15525](https://github.com/pulumi/pulumi/pull/15525)

- [sdk/nodejs] Add options to Workspace::removeStack()
  [#16333](https://github.com/pulumi/pulumi/pull/16333)

- [sdk/python] Automatically convert requirements.txt to pyproject.toml when using Poetry
  [#16346](https://github.com/pulumi/pulumi/pull/16346)

- [sdkgen/python] Generate TypedDict types for inputs
  [#15957](https://github.com/pulumi/pulumi/pull/15957)


### Bug Fixes

- [engine] Fix a panic when ignoring wildcard values with arrays of different length
  [#16406](https://github.com/pulumi/pulumi/pull/16406)

- [engine] Fix provider `Delete`s
  [#16441](https://github.com/pulumi/pulumi/pull/16441)

- [cli/engine] Fix --continue-on-error running indefinitely when a resource fails to be created or updated
  [#16371](https://github.com/pulumi/pulumi/pull/16371)

- [sdk/nodejs] Avoid an unhandled error when `dependencies` is missing from `package.json` during closure serialization
  [#16433](https://github.com/pulumi/pulumi/pull/16433)

- [cli/plugin] Fix plugin install command when plugin type is tool
  [#16407](https://github.com/pulumi/pulumi/pull/16407)

- [sdk/python] Fix Python SDK docs by escaping the trailing underscore in a docstring
  [#14866](https://github.com/pulumi/pulumi/pull/14866)

- [sdk/python] Don't incorrectly emit deprecation warnings for non-deprecated properties
  [#16400](https://github.com/pulumi/pulumi/pull/16400)

- [sdk/python] Handle extra CLI arguments passed policy packs plugins
  [#16402](https://github.com/pulumi/pulumi/pull/16402)

- [sdk/python] Add VIRTUAL_ENV environment variable when running inside a virtual environment
  [#16425](https://github.com/pulumi/pulumi/pull/16425)

- [sdk/python] Don't lift dunder attributes on `Output`s
  [#16439](https://github.com/pulumi/pulumi/pull/16439)


### Miscellaneous

- [sdk/{go,nodejs,python}] Add register resource transform alias for register stack transform
  [#16435](https://github.com/pulumi/pulumi/pull/16435)

- [cli/new] Instruct the user to use 'pulumi install' when using --generate-only
  [#16411](https://github.com/pulumi/pulumi/pull/16411)

## 3.120.0 (2024-06-12)


### Features

- [components/dotnet] Upgrade dotnet to 3.64.0
  [#16353](https://github.com/pulumi/pulumi/pull/16353)

- [cli/import] Add flag --json to pulumi import which would serialize the import diffs, operations, and overall output as JSON
  [#16342](https://github.com/pulumi/pulumi/pull/16342)

- [engine] Change `pulumi refresh` to report diffs relative to desired state instead of relative to only output changes. Use `PULUMI_ENABLE_LEGACY_REFRESH_DIFF` to revert to the old behaviour.

- [protobuf] Pass ProgramInfo to LanguageRuntime.About
  [#16311](https://github.com/pulumi/pulumi/pull/16311)

- [sdk/python] Support Poetry as Python toolchain
  [#16315](https://github.com/pulumi/pulumi/pull/16315)

- [sdk/python] Autoinstall dependencies using Poetry in GetRequiredPlugins
  [#16315](https://github.com/pulumi/pulumi/pull/16315)


### Bug Fixes

- [cli/{config,new}] Fix non-interactive flag for 'new' and 'config env' commands"
  [#16338](https://github.com/pulumi/pulumi/pull/16338)

- [programgen/go] Fix union type resolution in Go program generation
  [#16297](https://github.com/pulumi/pulumi/pull/16297)

- [sdk/nodejs] Only look for main in package.json if no entyrpoint was set via Pulumi.yaml
  [#16363](https://github.com/pulumi/pulumi/pull/16363)

- [sdk/python] Make sure no resource registrations are in progress while stack transforms are being registered


### Miscellaneous

- [pkg] Refactor plugin.Provider to a `Method(context.Context, MethodRequest) (MethodResponse, error)` style interface.
  [#16302](https://github.com/pulumi/pulumi/pull/16302)

- [programgen/nodejs] Sort dependencies in GenerateProject
  [#16341](https://github.com/pulumi/pulumi/pull/16341)

- [sdk/nodejs] Update current nodejs version to 22.x
  [#16378](https://github.com/pulumi/pulumi/pull/16378)

## 3.119.0 (2024-06-05)


### Features

- [cli] Incorporate v0.9.1 of the esc CLI.
  [#16322](https://github.com/pulumi/pulumi/pull/16322)

- [auto/{go,nodejs,python}] Add support for `--all` parameter of the `stack ls` command to the Automation API
  [#16266](https://github.com/pulumi/pulumi/pull/16266)

- [components/yaml] Upgrade pulumi-yaml to 1.8.0
  [#16325](https://github.com/pulumi/pulumi/pull/16325)

### Bug Fixes

- [cli/new] Populate pulumi:template tag also for interactively selected templates
  [#16308](https://github.com/pulumi/pulumi/pull/16308)

- [backend/service] Improve error reporting when policy pack download fails
  [#16306](https://github.com/pulumi/pulumi/pull/16306)


### Miscellaneous

- [sdk/python] Move dependency installation and python command invocation to Toolchain interface
  [#16243](https://github.com/pulumi/pulumi/pull/16243)

## 3.118.0 (2024-05-31)


### Features

- [sdk] Improve plugin parameterize interface
  [#16283](https://github.com/pulumi/pulumi/pull/16283)

- [sdk] Require consumers to set an explicit forward compatibility policy for forward compatibility in plugin.Provider
  [#16293](https://github.com/pulumi/pulumi/pull/16293)

- [programgen/go] Implement importPathPattern in Go language options to override emitted paths in generated Go programs
  [#16267](https://github.com/pulumi/pulumi/pull/16267)

- [sdk/{go,nodejs,python}] Make stack transforms a stable, non-experimental feature
  [#16282](https://github.com/pulumi/pulumi/pull/16282)


### Bug Fixes

- [auto/go] Add missing ContinueOnError option function
  [#16291](https://github.com/pulumi/pulumi/pull/16291)

- [cli/display] Don't rewrite in-progress replacement steps if an error occurs
  [#16292](https://github.com/pulumi/pulumi/pull/16292)

- [docs] Fix generating constructor examples for resources that have numeric enums as input
  [#16223](https://github.com/pulumi/pulumi/pull/16223)

- [engine] Fix panic with --continue-on-error on delete after failed create
  [#16261](https://github.com/pulumi/pulumi/pull/16261)

## 3.117.0 (2024-05-24)


### Features

- [engine] Guess ID references of dependant resources when generating code for import operations
  [#16208](https://github.com/pulumi/pulumi/pull/16208)


### Bug Fixes

- [engine] Check property dependencies and deleted-with relationships for target dependents
  [#16220](https://github.com/pulumi/pulumi/pull/16220)

- [engine] Propagate dependencies of untargeted resources correctly during targeted updates
  [#16247](https://github.com/pulumi/pulumi/pull/16247)

- [backend/diy] Rewrite DeletedWith references when renaming stacks
  [#16216](https://github.com/pulumi/pulumi/pull/16216)

- [cli/state] Fix state renames involving DeletedWith
  [#16260](https://github.com/pulumi/pulumi/pull/16260)

- [sdk/python] Use a separate type variable for static methods on Output
  [#16172](https://github.com/pulumi/pulumi/pull/16172)

- [sdk/python] Relax Output.all types to better match the implementation
  [#16172](https://github.com/pulumi/pulumi/pull/16172)

- [sdkgen/python] Generate __init__.py files for modules that only contain enumerations
  [#16229](https://github.com/pulumi/pulumi/pull/16229)

## 3.116.1 (2024-05-15)


### Features

- [docs] Resource docs: bump the number of displayed supporting types from 200 to 1000 by default
  [#16185](https://github.com/pulumi/pulumi/pull/16185)

- [sdk/go] Prefer pluginDownloadURLOverrides over PluginDownloadURL specified in the package
  [#16186](https://github.com/pulumi/pulumi/pull/16186)


### Bug Fixes

- [engine] Fix panic when using `pulumi up --refresh --continue-on-error`
  [#16184](https://github.com/pulumi/pulumi/pull/16184)

## 3.116.0 (2024-05-10)


### Bug Fixes

- [engine] Fix dataraces between snapshot and deployment systems.
  [#16148](https://github.com/pulumi/pulumi/pull/16148)

- [cli/display] Fix mangled diffs of strings containing url-encoded chars
  [#16147](https://github.com/pulumi/pulumi/pull/16147)

- [sdk/nodejs] Don't load punycode module in function serialization code
  [#16149](https://github.com/pulumi/pulumi/pull/16149)

- [sdk/nodejs] Return error in RPC response instead of exiting in the language runtime
  [#16162](https://github.com/pulumi/pulumi/pull/16162)

- [sdk/nodejs] Return the underlying error if we can't locate the pulumi SDK
  [#16160](https://github.com/pulumi/pulumi/pull/16160)

- [sdk/python] Provide more descriptive exception
  [#16098](https://github.com/pulumi/pulumi/pull/16098)

- [sdk/python] Fix typings for `from_input` and `all` to not return `Never` types.
  [#16139](https://github.com/pulumi/pulumi/pull/16139)

- [sdk/python] Fix a race condition in output handling
  [#16155](https://github.com/pulumi/pulumi/pull/16155)


### Miscellaneous

- [pkg] Upgrade pulumi-java to v0.11.0
  [#16159](https://github.com/pulumi/pulumi/pull/16159)

## 3.115.2 (2024-05-06)


### Bug Fixes

- [cli/display] Fix a deadlock in the display code
  [#16129](https://github.com/pulumi/pulumi/pull/16129)

- [cli/engine] Revert "Make --expect-no-changes fail even if the only changes are output changes"
  [#16131](https://github.com/pulumi/pulumi/pull/16131)

- [engine] Normalize provider version during default provider lookup
  [#16109](https://github.com/pulumi/pulumi/pull/16109)

## 3.115.1 (2024-05-06)


### Bug Fixes

- [backend] Fix concurrent reads from and writes to display resource timer maps
  [#16101](https://github.com/pulumi/pulumi/pull/16101)

- [engine] Better handle property dependencies and deleted-with relationships when pruning URNs, verifying snapshot integrity and computing dependency graphs.
  [#16088](https://github.com/pulumi/pulumi/pull/16088)

- [engine] Fix folder archive outside of cwd.

- [programgen/python] Sort generated requirements.txt files when generating Python programs
  [#16115](https://github.com/pulumi/pulumi/pull/16115)

## 3.115.0 (2024-05-02)


### Features

- [auto/{go,nodejs,python}] Add support for --import-file option on Preview with Automation API
  [#16071](https://github.com/pulumi/pulumi/pull/16071)

- [sdk/{go,nodejs,python}] Make transforms a stable, non-experimental feature
  [#16080](https://github.com/pulumi/pulumi/pull/16080)

- [sdk/python] Update python dynamic provider types for inputs to Dict[str, Any], from Any
  [#16102](https://github.com/pulumi/pulumi/pull/16102)

- [components/yaml] Upgrade pulumi-yaml to 1.7.0
  [#16082](https://github.com/pulumi/pulumi/pull/16082)


### Bug Fixes

- [engine] Fix an issue with archives/assets at paths outside cwd.
  [#16100](https://github.com/pulumi/pulumi/pull/16100)

- [cli/display] Avoid showing a diff when the provider returns DIFF_NONE
  [#16024](https://github.com/pulumi/pulumi/pull/16024)

- [backend/{diy,service}] Promote snapshot closure errors from diagnostics to actual errors
  [#16090](https://github.com/pulumi/pulumi/pull/16090)

- [cli/engine] Make --expect-no-changes fail even if the only changes are output changes
  [#15903](https://github.com/pulumi/pulumi/pull/15903)

## 3.114.0 (2024-04-26)


### Features

- [auto/{go,nodejs,python}] Add support for the continue-on-error parameter of the up command to the Automation API
  [#15953](https://github.com/pulumi/pulumi/pull/15953)

- [engine] Add a --continue-on-error flag to pulumi up
  [#15740](https://github.com/pulumi/pulumi/pull/15740)


### Bug Fixes

- [pkg] Deserialize assets with their sig
  [#16073](https://github.com/pulumi/pulumi/pull/16073)

- [cli/display] Fix output of the diff display, making sure it shows diffs from refreshes
  [#16065](https://github.com/pulumi/pulumi/pull/16065)

- [auto/python] Ensure async context is not shared between multiple programs
  [#16063](https://github.com/pulumi/pulumi/pull/16063)

- [sdk/nodejs] Fix a race condition that could cause the NodeJS runtime to terminate before finishing all work
  [#16005](https://github.com/pulumi/pulumi/pull/16005)

- [sdk/python] Fix an exception when setting providers resource option with a dict
  [#16022](https://github.com/pulumi/pulumi/pull/16022)

- [sdk/python] Fix event loop tracking in the python SDK when using remote transforms
  [#16039](https://github.com/pulumi/pulumi/pull/16039)

- [sdk/python] Workaround lazy module loading regression
  [#16038](https://github.com/pulumi/pulumi/pull/16038)

- [sdk/python] Fix a memory leak in tracking outputs
  [#16057](https://github.com/pulumi/pulumi/pull/16057)


### Miscellaneous

- [cli/plugin] Move PluginKind type definition into apitype and re-export for backward compatibility
  [#15946](https://github.com/pulumi/pulumi/pull/15946)

## 3.113.3 (2024-04-19)


### Features

- [cli/about] Add plugin kind to the about output
  [#15996](https://github.com/pulumi/pulumi/pull/15996)


### Bug Fixes

- [engine] Remove locks between snapshot and executor systems
  [#15998](https://github.com/pulumi/pulumi/pull/15998)

## 3.113.2 (2024-04-18)


### Features

- [backend/{diy,service}] Elide state file writes for unchanged component outputs
  [#15976](https://github.com/pulumi/pulumi/pull/15976)


### Bug Fixes

- [engine] Display the entire preview with diff when a protected resource needs replacement
  [#15969](https://github.com/pulumi/pulumi/pull/15969)

## 3.113.1 (2024-04-18)


### Features

- [auto/{go,nodejs,python}] Add support for inheritSettings to go, nodejs and python automation API.
  [#15684](https://github.com/pulumi/pulumi/pull/15684)


### Bug Fixes

- [backend] Fix incorrect dependency sorting in snapshot

## 3.113.0 (2024-04-15)


### Features

- [sdk/nodejs] Make TypeScript and ts-node optional peer dependencies to allow using user specified versions
  [#15622](https://github.com/pulumi/pulumi/pull/15622)
  
  Note: TypeScript and ts-node are now optional peer dependencies of the Node.js SDK. This makes its possible to chose any version of these packages by adding them as dependency or devDependency to your package.json. If these optional peer dependencies are not installed, Pulumi will fallback to bundled versions included in the Node.js SDK to maintain backwards compatibility. As a side effect of this change, the `tsc` binary is no longer available in `node_modules/.bin/tsc`. If you rely on `tsc` being available in your project, add it as a dependency or devDependency to your package.json.

- [sdk/python] Add 'typeChecker' runtime option to the Python language host
  [#15725](https://github.com/pulumi/pulumi/pull/15725)

- [auto/{go,nodejs,python}] Add support for continue-on-error parameter of the destroy command to the Automation API
  [#15921](https://github.com/pulumi/pulumi/pull/15921)

- [cli] Support always fully qualifying stack names in CLI output
  [#15857](https://github.com/pulumi/pulumi/pull/15857)

- [cli] Add --no-plugins and --no-dependencies to `pulumi install`
  [#15910](https://github.com/pulumi/pulumi/pull/15910)

- [docs] Implement Java constructor syntax examples
  [#15805](https://github.com/pulumi/pulumi/pull/15805)

- [sdk/go] Allow unknowns during `pulumi up`
  [#15942](https://github.com/pulumi/pulumi/pull/15942)

- [sdk/{nodejs,python}] Allow apply to have unknown values during updates
  [#15898](https://github.com/pulumi/pulumi/pull/15898)


### Bug Fixes

- [auto] Tolerate missing stack and bookkeeping files in ProgramTest
  [#15863](https://github.com/pulumi/pulumi/pull/15863)

- [backend/diy] Fix race condition when listing stacks
  [#15931](https://github.com/pulumi/pulumi/pull/15931)

- [cli] Fix a panic when user's home directory could not be looked up
  [#15872](https://github.com/pulumi/pulumi/pull/15872)

- [cli] Fix some commands that didn't respect `--disable-integrity-checking`
  [#15911](https://github.com/pulumi/pulumi/pull/15911)

- [auto/go] Avoid flakyness when reading the event log from pulumi commands
  [#15856](https://github.com/pulumi/pulumi/pull/15856)

- [engine] Resource transforms on component resources now apply to children correctly
  [#15846](https://github.com/pulumi/pulumi/pull/15846)

- [programgen/dotnet] Remove trailing whitespace from emitted DependsOn resource option expressions
  [#15892](https://github.com/pulumi/pulumi/pull/15892)

- [sdk/go] Fix Provider and Providers options in Go transform functions
  [#15885](https://github.com/pulumi/pulumi/pull/15885)

- [sdk/nodejs] Handle serialization of aliases for well known native functions
  [#15873](https://github.com/pulumi/pulumi/pull/15873)

- [sdk/nodejs] Correctly serialise functions whose code would make use of reserved identifiers
  [#15879](https://github.com/pulumi/pulumi/pull/15879)

- [sdk/nodejs] Serialize function values obtained from Function.bind
  [#15887](https://github.com/pulumi/pulumi/pull/15887)

- [sdk/python] Improve types of getters in Python SDK
  [#15865](https://github.com/pulumi/pulumi/pull/15865)

- [sdkgen/{dotnet,go}] Fix SDK-generation when referencing shared types in config variables
  [#15772](https://github.com/pulumi/pulumi/pull/15772)


### Miscellaneous

- [backend/diy] Upgrade gocloud.dev dependency to 0.37
  [#15924](https://github.com/pulumi/pulumi/pull/15924)

- [sdk/nodejs] Update builtin module list for function serialization
  [#15830](https://github.com/pulumi/pulumi/pull/15830)

- [sdk/nodejs] Set package.json engines to node >= 18
  [#15845](https://github.com/pulumi/pulumi/pull/15845)

## 3.112.0 (2024-03-27)


### Features

- [docs] Implement constructor syntax examples for every resource in typescript, python, csharp and go
  [#15624](https://github.com/pulumi/pulumi/pull/15624)

- [docs] Implement YAML constructor syntax examples in the docs
  [#15791](https://github.com/pulumi/pulumi/pull/15791)

- [engine] Send output values with property dependency information to transform functions
  [#15637](https://github.com/pulumi/pulumi/pull/15637)

- [engine] Add a --continue-on-error flag to pulumi destroy
  [#15727](https://github.com/pulumi/pulumi/pull/15727)

- [sdk/go] Make `property.Map` keyed by `string` not `MapKey`
  [#15767](https://github.com/pulumi/pulumi/pull/15767)

- [sdk/nodejs] Make function serialization work with typescript 4 and 5
  [#15761](https://github.com/pulumi/pulumi/pull/15761)

- [sdk/python] Improve the error message when depends_on is passed objects of the wrong type
  [#15737](https://github.com/pulumi/pulumi/pull/15737)


### Bug Fixes

- [auto/{go,python}] Make sure to read complete lines before trying to deserialize them as engine events
  [#15778](https://github.com/pulumi/pulumi/pull/15778)
  [#15798](https://github.com/pulumi/pulumi/pull/15798)

- [auto/{go,python}] Use the full path when running pulumi from a custom CLI install
  [#15802](https://github.com/pulumi/pulumi/pull/15802)

- [cli/plugin] Fix installing local language plugins on Windows
  [#15715](https://github.com/pulumi/pulumi/pull/15715)

- [engine] Don't delete stack outputs on failed deployments
  [#15754](https://github.com/pulumi/pulumi/pull/15754)

- [engine] Fix a panic when updating provider version in a run using --target
  [#15716](https://github.com/pulumi/pulumi/pull/15716)

- [engine] Handle that Assets & Archives can be returned from providers without content.
  [#15736](https://github.com/pulumi/pulumi/pull/15736)

- [engine] Fix the engine trying to delete a protected resource caught in a replace chain
  [#15776](https://github.com/pulumi/pulumi/pull/15776)

- [sdkgen/docs] Add missing newline for `Coming soon!`
  [#15783](https://github.com/pulumi/pulumi/pull/15783)

- [programgen/dotnet] Fix generated code for a list of resources used in resource option DependsOn
  [#15773](https://github.com/pulumi/pulumi/pull/15773)

- [programgen/{dotnet,go}] Fixes emitted code for object expressions assigned to properties of type Any
  [#15770](https://github.com/pulumi/pulumi/pull/15770)

- [sdk/go] Fix lookup of plugin and program dependencies when using Go workspaces
  [#15743](https://github.com/pulumi/pulumi/pull/15743)

- [sdk/nodejs] Export automation.tag.TagMap type
  [#15774](https://github.com/pulumi/pulumi/pull/15774)

- [sdk/python] Wait only for pending outputs in the Python SDK, not all pending asyncio tasks
  [#15744](https://github.com/pulumi/pulumi/pull/15744)


### Miscellaneous

- [sdk/nodejs] Reorganize function serialization tests
  [#15753](https://github.com/pulumi/pulumi/pull/15753)

- [sdk/nodejs] Move mockpackage tests to closure integration tests
  [#15757](https://github.com/pulumi/pulumi/pull/15757)

## 3.111.1 (2024-03-15)


### Bug Fixes

- [cli/display] Fix superfluous newlines being written during updates

- [programgen/{dotnet,go,nodejs,python}] Fix enum resolution from types of the form union[string, enum]
  [#15696](https://github.com/pulumi/pulumi/pull/15696)

## 3.111.0 (2024-03-15)


### Features

- [auto/go] Support remote deployment executor image
  [#15697](https://github.com/pulumi/pulumi/pull/15697)


### Bug Fixes

- [engine] Test and fix the engine filling in property dependencies to provider constructs

- [sdkgen/go] Ensure package generation for Go doesn't panic when encountering overly nested arrays or maps of primitive types
  [#15680](https://github.com/pulumi/pulumi/pull/15680)

## 3.110.0 (2024-03-14)


### Features

- [cli] Make "pulumi dn" an alias for "pulumi destroy"
  [#15650](https://github.com/pulumi/pulumi/pull/15650)

- [yaml] Update yaml to v1.6.0
  [#15661](https://github.com/pulumi/pulumi/pull/15661)

- [sdk/python] Add experimental support to the Python SDK for the new transforms system
  [#15376](https://github.com/pulumi/pulumi/pull/15376)


### Bug Fixes

- [cli/state] Add `--yes` to `state upgrade`
  [#15648](https://github.com/pulumi/pulumi/pull/15648)

- [programgen/{dotnet,go,python}] Fix panic when generating programs for MLC packages where they include type references to external packages
  [#15605](https://github.com/pulumi/pulumi/pull/15605)

- [programgen/go] Fix optional primitive values being derefrenced
  [#15592](https://github.com/pulumi/pulumi/pull/15592)

- [sdk/go] Await output properties from Construct/Call before closing the Context
  [#15611](https://github.com/pulumi/pulumi/pull/15611)

- [sdk/nodejs] Fix codepaths computation when working dir is nested relative to package.json
  [#15601](https://github.com/pulumi/pulumi/pull/15601)

- [sdk/nodejs] Replace glob with fdir to avoid an indirect dependency on inflight
  [#15617](https://github.com/pulumi/pulumi/pull/15617)

- [sdkgen/python] Make replace-on-changes values camelCased not kebab_cased
  [#15666](https://github.com/pulumi/pulumi/pull/15666)

## 3.109.0 (2024-03-07)


### Features

- [auto/{go,nodejs,python}] Add support for suppress progress and suppress outputs parameters in the Automation API
  [#15596](https://github.com/pulumi/pulumi/pull/15596)

- [pkg] Make schema.NewPluginLoader respect PULUMI_DEBUG_PROVIDERS, which enables Pulumi YAML programs to work correctly with this feature
  [#15526](https://github.com/pulumi/pulumi/pull/15526)

- [sdk/dotnet] Update dotnet language host to 3.60.0
  [#15609](https://github.com/pulumi/pulumi/pull/15609)

- [sdk/nodejs] Add experimental support to the NodeJS SDK for the new transforms system.
  [#15532](https://github.com/pulumi/pulumi/pull/15532)

- [sdk/python] Add support for asynchronous invokes via a new `invoke_async` function
  [#15602](https://github.com/pulumi/pulumi/pull/15602)

- [sdkgen/dotnet] Support for non-overlay components in codegen for pulumi-kubernetes provider
  [#15490](https://github.com/pulumi/pulumi/pull/15490)


### Bug Fixes

- [cli] Fix a panic when the secrets provider is missing from the deployment snapshot
  [#15599](https://github.com/pulumi/pulumi/pull/15599)

- [backend/service] Make decrypt/encrypt network calls retryable to help work around network hiccups
  [#15600](https://github.com/pulumi/pulumi/pull/15600)

- [cli/new] Strip credentials and query strings from template URLs saved to project
  [#15586](https://github.com/pulumi/pulumi/pull/15586)

- [engine] Fix an issue where snapshots could become invalid when doing a targeted up
  [#15476](https://github.com/pulumi/pulumi/pull/15476)

- [engine] Downgrade remediate policy violations to mandatory

- [pkg/testing] Make ProgramTest use a temporary PULUMI_HOME for each test
  [#15568](https://github.com/pulumi/pulumi/pull/15568)

- [sdkgen/dotnet] Codegen fix for resources without constant input properties
  [#15488](https://github.com/pulumi/pulumi/pull/15488)

- [sdk/nodejs] Properly capture node:crypto and global.crypto in node 19+
  [#15492](https://github.com/pulumi/pulumi/pull/15492)

- [sdk/python] Fix determining plugins for old packages in the Python language host
  [#15576](https://github.com/pulumi/pulumi/pull/15576)

## 3.108.1 (2024-03-01)


### Bug Fixes

- [sdk/nodejs] Move @types/glob to dev dependencies
  [#15544](https://github.com/pulumi/pulumi/pull/15544)

## 3.108.0 (2024-02-29)


### Features

- [cli/state] Exit immediately from state edit when no change was made
  [#15514](https://github.com/pulumi/pulumi/pull/15514)

- [docs] Adds ability to process docs without Examples logic, using `<!--Start PulumiCodeChooser -->` markers in incoming schema descriptions
  [#15475](https://github.com/pulumi/pulumi/pull/15475)

- [pkg] Adds simple vim keyboard shortcuts to the live tree view (j,k,g,G,Ctrl+F,Ctrl+B) and also wires up Home and End keys
  [#15418](https://github.com/pulumi/pulumi/pull/15418)

- [sdk/go] Add experimental support to the Go SDK for the new transforms system.
  [#15355](https://github.com/pulumi/pulumi/pull/15355)


### Bug Fixes

- [ci] Use SYSTEM_PULLREQUEST_SOURCECOMMITID for AZ pipeline on GH PR
  [#15513](https://github.com/pulumi/pulumi/pull/15513)

- [engine] Fix root and program paths to always be absolute.
  [#15470](https://github.com/pulumi/pulumi/pull/15470)

- [pkg] Tag new pkg versions on a commit on the main branch
  [#15515](https://github.com/pulumi/pulumi/pull/15515)

- [sdk/nodejs] Handle yarn/npm workspaces when computing codepaths for function serialization
  [#15426](https://github.com/pulumi/pulumi/pull/15426)

- [sdk/nodejs] Replace deprecated read-package-tree with @npmcli/arborist
  [#15503](https://github.com/pulumi/pulumi/pull/15503)

- [sdk/nodejs] Upgrade to @grpc/grpc-js 1.10.1
  [#15500](https://github.com/pulumi/pulumi/pull/15500)

- [sdk/nodejs] Regenerate yarn.lock to fix lru-cache hoisting
  [#15543](https://github.com/pulumi/pulumi/pull/15543)


### Miscellaneous

- [backend/diy] Remove warning about non-project mode deprecation.
  [#15497](https://github.com/pulumi/pulumi/pull/15497)

## 3.107.0 (2024-02-21)


### Features

- [cli/config] Adds an `--open` flag to `pulumi config` command which resolves the environment listed in the stack configuration.
  [#15469](https://github.com/pulumi/pulumi/pull/15469)

- [auto/go] Automation API support for `pulumi refresh --preview-only`
  [#15340](https://github.com/pulumi/pulumi/pull/15340)

- [engine] Add support for remote transforms to the engine.
  [#15290](https://github.com/pulumi/pulumi/pull/15290)

- [pkg/testing] Add a InstallDevReleases option to ProgramTest, to install pulumi dev SDKs
  [#15387](https://github.com/pulumi/pulumi/pull/15387)

- [programgen/{dotnet,nodejs,python}] Emit Output-returning JSON serialization methods without rewriting applies for top-level function expression
  [#15371](https://github.com/pulumi/pulumi/pull/15371)

- [sdk/nodejs] Detect npm and yarn workspaces setups when installing dependencies
  [#15421](https://github.com/pulumi/pulumi/pull/15421)

- [sdk/nodejs] Use pnpm as package manager if we find a pnpm-lock.yaml file
  [#15456](https://github.com/pulumi/pulumi/pull/15456)


### Bug Fixes

- [docs] Fixes docs generator parent module computation
  [#15035](https://github.com/pulumi/pulumi/pull/15035)

- [engine] Test and fix the engine filling in args dependencies to provider calls.
  [#15450](https://github.com/pulumi/pulumi/pull/15450)

- [programgen] Fix infinite recursion when binding invoke signature into promises without accounting for recursive type references
  [#15463](https://github.com/pulumi/pulumi/pull/15463)

## 3.106.0 (2024-02-16)


### Features

- [components] Component providers can return output values in their response to the engine.
  [#15408](https://github.com/pulumi/pulumi/pull/15408)

- [programgen/{dotnet,go,nodejs,python}] Emit missing trivia for resources and local variables
  [#15419](https://github.com/pulumi/pulumi/pull/15419)

- [sdk/{nodejs,python}] Publish dev versions of the nodejs and python SDKs
  [#15299](https://github.com/pulumi/pulumi/pull/15299)


### Bug Fixes

- [cli] Fix `pulumi destroy` to fill in stack config with the secret config from state, not fresh secret config.
  [#15432](https://github.com/pulumi/pulumi/pull/15432)

- [engine] Engine no longer assumes program dependencies are specified as semantic versions.
  [#15409](https://github.com/pulumi/pulumi/pull/15409)

- [components/go] Component providers now correctly return output values to the engine.
  [#15405](https://github.com/pulumi/pulumi/pull/15405)


### Miscellaneous

- [protobuf] Split CallRequest into ResourceCallRequest for the ResourceMonitor service.
  [#15404](https://github.com/pulumi/pulumi/pull/15404)

- [backend/diy] Add a warning that non-project mode will be deprecated at some point.
  [#15411](https://github.com/pulumi/pulumi/pull/15411)

## 3.105.0 (2024-02-07)


### Features

- [auto/go] Adds support for `--refresh` to Stack.Up(), Stack.Preview() and Stack.Destroy() via go automation api
  [#15350](https://github.com/pulumi/pulumi/pull/15350)

- [cli] Adds a `preview-only` flag to `pulumi refresh`.
  [#15330](https://github.com/pulumi/pulumi/pull/15330)

- [cli] Adds `preview-only` flag for `pulumi destroy` and `pulumi import`
  [#15336](https://github.com/pulumi/pulumi/pull/15336)

- [engine] Translate all Computed and Secret values to OutputValues for Construct and Call methods.
  [#15362](https://github.com/pulumi/pulumi/pull/15362)

- [cli/display] Add --suppress-progress option to not print dots
  [#14690](https://github.com/pulumi/pulumi/pull/14690)

- [sdk/go] Add `UpgradeToOutputValues` to `MarshalOptions`.
  [#15349](https://github.com/pulumi/pulumi/pull/15349)

- [cli/plugin] Add experimental `plugin run` command for running plugin binaries directly.
  [#12613](https://github.com/pulumi/pulumi/pull/12613)

- [sdkgen/python] Update the default minimum required version of Python to 3.8 or greater for generated provider SDKs.
  [#15368](https://github.com/pulumi/pulumi/pull/15368)


### Bug Fixes

- [backend/diy] Fix an issue where state stored on a mounted device would result in errors
  [#15375](https://github.com/pulumi/pulumi/pull/15375)

- [cli/state] Fix a panic when trying to delete a provider from the state that's still referenced.
  [#15322](https://github.com/pulumi/pulumi/pull/15322)

- [cli/state] Fix a nil reference panic in the `state edit` command.
  [#15354](https://github.com/pulumi/pulumi/pull/15354)


### Miscellaneous

- [docs] Add kubernetes as a supported pulumi convert language
  [#15359](https://github.com/pulumi/pulumi/pull/15359)

- [sdk/python] Require Python 3.8 or greater.
  [#15363](https://github.com/pulumi/pulumi/pull/15363)

- [sdk/python] Upgrade grpcio to 1.60.1
  [#15366](https://github.com/pulumi/pulumi/pull/15366)

## 3.104.2 (2024-02-01)


### Bug Fixes

- [backend/diy] Upgrade gocloud.dev and fix an issue with azurekeyvault keys.
  [#15334](https://github.com/pulumi/pulumi/pull/15334)

## 3.104.1 (2024-02-01)


### Bug Fixes

- [backend/diy] Revert gocloud.dev upgrade
  [#15333](https://github.com/pulumi/pulumi/pull/15333)

## 3.104.0 (2024-01-31)


### Features

- [backend] Allows the PULUMI_SKIP_CHECKPOINTS environment variable to be set without requiring the PULUMI_EXPERIMENTAL flag.
  [#15318](https://github.com/pulumi/pulumi/pull/15318)

- [auto/go] Add new API to install the Pulumi CLI from the Automation API
  [#15049](https://github.com/pulumi/pulumi/pull/15049)

- [auto/nodejs] Allow disabling version validation when using a custom PulumiCommand instance
  [#15242](https://github.com/pulumi/pulumi/pull/15242)

- [auto/python] Add new API to install the Pulumi CLI
  [#15204](https://github.com/pulumi/pulumi/pull/15204)

- [auto/python] Inline programs can now be defined as async functions.
  [#15278](https://github.com/pulumi/pulumi/pull/15278)

- [pkg/testing] Add RequireEmptyPreviewAfterRefresh option to ProgramTest


### Bug Fixes

- [engine] Fix a hang in preview --import-file.
  [#15203](https://github.com/pulumi/pulumi/pull/15203)

- [engine] Engine will now error if aliases request a parent with no URN.
  [#15232](https://github.com/pulumi/pulumi/pull/15232)

- [engine] Fix stack name validation when PULUMI_DISABLE_VALIDATION isn't set.
  [#15245](https://github.com/pulumi/pulumi/pull/15245)

- [engine] Fix a performance issue doing unneeded secret encryption.
  [#15306](https://github.com/pulumi/pulumi/pull/15306)

- [sdk/go] Include error message in local workspace validation.
  [#15279](https://github.com/pulumi/pulumi/pull/15279)

- [sdkgen/go] Remove pulumix references from generated enums
  [#15280](https://github.com/pulumi/pulumi/pull/15280)

- [programgen/nodejs] Fixes generated expression for filebase64 function to use fs.readFileSync directly with base64 encoding option
  [#15253](https://github.com/pulumi/pulumi/pull/15253)

- [sdkgen/python] Use importlib.metadata instead of pkg_resources
  [#15266](https://github.com/pulumi/pulumi/pull/15266)


### Miscellaneous

- [auto/go] Remove obsolete note from FullyQualifiedStackName comment.
  [#15281](https://github.com/pulumi/pulumi/pull/15281)

- [backend/filestate] Upgrade gocloud.dev to the latest version
  [#15202](https://github.com/pulumi/pulumi/pull/15202)

- [sdk/python] Remove compatability code for Python 3.7 and below.
  [#15276](https://github.com/pulumi/pulumi/pull/15276)

## 3.103.1 (2024-01-25)


### Bug Fixes

- [sdk/nodejs] Include @types/semver as a dependency
  [#15251](https://github.com/pulumi/pulumi/pull/15251)

## 3.103.0 (2024-01-24)


### Features

- [engine] Allow import plugins to define components and logical names.
  [#15199](https://github.com/pulumi/pulumi/pull/15199)

- [cli/display] Incremental improvement on the output when installing plugins
  [#15201](https://github.com/pulumi/pulumi/pull/15201)

- [sdk] Bake the release version into the SDK
  [#15185](https://github.com/pulumi/pulumi/pull/15185)

- [sdk/go] Parse config paths strictly
  [#15173](https://github.com/pulumi/pulumi/pull/15173)

- [cli/new] Adds pulumi:template tag to `pulumi new` created projects
  [#15056](https://github.com/pulumi/pulumi/pull/15056)

- [auto/nodejs] Add new API to install the Pulumi CLI from the Automation API
  [#14991](https://github.com/pulumi/pulumi/pull/14991)

- [sdk/python] Add support for Python 3.12
  [#15190](https://github.com/pulumi/pulumi/pull/15190)


### Bug Fixes

- [engine] Fix a bug where mapping lookup could sometimes lead to an infinite loop.
  [#15200](https://github.com/pulumi/pulumi/pull/15200)

- [engine] Remove an incorrect assert that resources must have inputs.
  [#15197](https://github.com/pulumi/pulumi/pull/15197)

- [cli/display] Improve output when installing policy packs
  [#15186](https://github.com/pulumi/pulumi/pull/15186)

- [sdk/go] Removes `omitempty` from StepEventMetadata.DetailedDiff
  [#15213](https://github.com/pulumi/pulumi/pull/15213)

- [sdk/go] Replace a deleted type used by Pulumi Cloud code.
  [#15216](https://github.com/pulumi/pulumi/pull/15216)


### Miscellaneous

- [yaml] Upgrade yaml to v1.5.0
  [#15214](https://github.com/pulumi/pulumi/pull/15214)

## 3.102.0 (2024-01-18)


### Features

- [sdk/go] Add WithValue to pulumi.Context
  [#15149](https://github.com/pulumi/pulumi/pull/15149)


### Bug Fixes

- [cli] Fix a panic when user's home directory could not be looked up.
  [#15160](https://github.com/pulumi/pulumi/pull/15160)

- [cli/display] Fix JSON/YAML value diff displays.
  [#15171](https://github.com/pulumi/pulumi/pull/15171)

- [sdk/go] Update github.com/cloudflare/circl to v1.3.7.
  [#15151](https://github.com/pulumi/pulumi/pull/15151)

- [cli/import] --import-file now omits empty resource lists.
  [#15132](https://github.com/pulumi/pulumi/pull/15132)

- [sdk/python] Allow remote components to use output property called id
  [#15115](https://github.com/pulumi/pulumi/pull/15115)


### Miscellaneous

- [sdkgen] Emit a warning when using id or urn as resource outputs
  [#15060](https://github.com/pulumi/pulumi/pull/15060)

## 3.101.1 (2024-01-10)


### Bug Fixes

- [backend/filestate] Revert gocloud.dev upgrade to fix regressions introduced by the upgrade.
  [#15128](https://github.com/pulumi/pulumi/pull/15128)

## 3.101.0 (2024-01-09)


### Features

- [cli] Adds a flag that allows inserting a fragment into the dot file when generating a graph. This can be used for styling the graph elements, setting properties etc.
  [#14858](https://github.com/pulumi/pulumi/pull/14858)


### Bug Fixes

- [engine] Fix an uncommon datarace with replace steps.
  [#15112](https://github.com/pulumi/pulumi/pull/15112)

- [sdkgen/go] Revert using plain object type when the plainness is shallow and we should use inputty-types instead
  [#15059](https://github.com/pulumi/pulumi/pull/15059)

- [cli/state] Fix a panic in pulumi state when no snapshots are available
  [#15045](https://github.com/pulumi/pulumi/pull/15045)

- [sdkgen/python] Fixes resource imports when importing across different modules
  [#14832](https://github.com/pulumi/pulumi/pull/14832)


### Miscellaneous

- [backend/filestate] Upgrade gocloud.dev to the latest version
  [#15011](https://github.com/pulumi/pulumi/pull/15011)

## 3.100.0 (2024-01-03)


### Features

- [auto/{go,nodejs,python}] Adds ListEnvironments support to Go, Nodejs and Python Automation API.
  [#14995](https://github.com/pulumi/pulumi/pull/14995)

- [cli/display] Warn correctly about new versions being availablen when using the CLI dev channel
  [#14954](https://github.com/pulumi/pulumi/pull/14954)


### Bug Fixes

- [cli/new] Fixes duplicate printing of the AI prompt & answer on Windows.
  [#15010](https://github.com/pulumi/pulumi/pull/15010)

- [engine] Fix bug where unimported resources (of different types) with the same name would cause `--import-file` to panic.
  [#15008](https://github.com/pulumi/pulumi/pull/15008)

- [engine] Default parallel operations to a reasonable limit.
  [#15016](https://github.com/pulumi/pulumi/pull/15016)

- [programgen] Fixes type-annotating nested resource properties when these have quoted keys
  [#15001](https://github.com/pulumi/pulumi/pull/15001)

- [sdkgen] Temporarily revert validation of `urn` and `id` resource output properties
  [#15025](https://github.com/pulumi/pulumi/pull/15025)

- [programgen/{dotnet,python}] Allow object keys to be template expressions such as static quoted strings
  [#15000](https://github.com/pulumi/pulumi/pull/15000)

- [backend/service] Exclude internal events from those sent to Pulumi Cloud.
  [#14972](https://github.com/pulumi/pulumi/pull/14972)

- [sdk/go] fixes fulfillValue error when joining a nil output state
  [#14949](https://github.com/pulumi/pulumi/pull/14949)


### Miscellaneous

- [pkg] Upgrade pulumi-java to v0.9.9
  [#15007](https://github.com/pulumi/pulumi/pull/15007)

- [yaml] Upgrade yaml to v1.4.5
  [#15007](https://github.com/pulumi/pulumi/pull/15007)

## 3.99.0 (2023-12-20)


### Features

- [cli/config] Adds `pulumi config env ls` command to list the environment imports declared in a stack configuration.
  [#14855](https://github.com/pulumi/pulumi/pull/14855)

- [cli/new] Adds pulumi new --ai functionality.
  [#14685](https://github.com/pulumi/pulumi/pull/14685)

- [sdk/nodejs] Add an environment variable (`PULUMI_ERROR_OUTPUT_STRING`) to throw when an output tries to convert to a string.
  [#14811](https://github.com/pulumi/pulumi/pull/14811)


### Bug Fixes

- [auto/nodejs] Always run cleanup for refresh and destroy commands
  [#14948](https://github.com/pulumi/pulumi/pull/14948)

- [auto/nodejs] Don't mutate original stack settings when saving
  [#14952](https://github.com/pulumi/pulumi/pull/14952)

- [programgen] Avoid pretty printing large object graphs when a resource property doesn't type-check when binding PCL programs
  [#14864](https://github.com/pulumi/pulumi/pull/14864)

- [cli/config] Fixes config copy command to also copy environments from the source stack
  [#14847](https://github.com/pulumi/pulumi/pull/14847)

- [cli/config] Fix a bug in `pulumi config env ls --json` where the json flag was not being correctly passed through.
  [#14961](https://github.com/pulumi/pulumi/pull/14961)

- [programgen/go] Fix required config variables of type bool and number
  [#14958](https://github.com/pulumi/pulumi/pull/14958)


### Miscellaneous

- [cli] Update esc to v0.6.2
  [#14960](https://github.com/pulumi/pulumi/pull/14960)

- [yaml] Upgrade yaml to 1.4.4
  [#14963](https://github.com/pulumi/pulumi/pull/14963)

## 3.98.0 (2023-12-19)


### Features

- [cli/import] Import can now distinguish between logical names and source names.
  [#14745](https://github.com/pulumi/pulumi/pull/14745)


### Bug Fixes

- [programgen/{dotnet,go,nodejs,python}] Fix generated utility functions for filebase64, filebase64sha256, sha1 and mimeType
  [#14857](https://github.com/pulumi/pulumi/pull/14857)

- [programgen/{nodejs,python}] Fix duplicated import statements when instantiating a component multiple times
  [#14829](https://github.com/pulumi/pulumi/pull/14829)


### Miscellaneous

- [cli] Update esc to v0.6.1
  [#14939](https://github.com/pulumi/pulumi/pull/14939)

## 3.97.0 (2023-12-14)


### Features

- [auto/go] Add `ChangeSecretsProvider` to workspace and stack APIs.
  [#14039](https://github.com/pulumi/pulumi/pull/14039)

- [auto/go] Adds AddEnvironments and RemoveEnvironment functions to Stack and LocalWorkspace types for Go Automation API.
  [#14785](https://github.com/pulumi/pulumi/pull/14785)

- [auto/nodejs] Adds addEnvironments and removeEnvironment functions to Stack and LocalWorkspace classes for Nodejs Automation API.
  [#14788](https://github.com/pulumi/pulumi/pull/14788)

- [auto/python] Adds add_environments and remove_environment functions to Stack and LocalWorkspace classes for python Automation API.
  [#14776](https://github.com/pulumi/pulumi/pull/14776)


### Bug Fixes

- [sdk/nodejs] Fix a bug in nodejs providers returning empty inputs on read.
  [#14803](https://github.com/pulumi/pulumi/pull/14803)

- [sdkgen/go] Fix generated usage documentation for enum input types
  [#14739](https://github.com/pulumi/pulumi/pull/14739)

## 3.96.2 (2023-12-08)


### Features

- [cli] The CLI now uses the yaml converter plugin rather than yaml convert logic linked in.
  [#14437](https://github.com/pulumi/pulumi/pull/14437)


### Bug Fixes

- [cli/display] Fixes displaying `warning: GOCOVERDIR not set, no coverage data emitted`
  [#14804](https://github.com/pulumi/pulumi/pull/14804)

- [engine] Don't validate URNs, this was causing issues with unexpected data from filestate backends.
  [#14741](https://github.com/pulumi/pulumi/pull/14741)

## 3.96.1 (2023-12-07)


### Bug Fixes

- [sdkgen/nodejs] Include @types/google-protobuf as a dependency

## 3.96.0 (2023-12-07)


### Features

- [cli] Add `--import-file` to `pulumi preview` to generate a placeholder import file for every resource that needs to Create.
  [#14548](https://github.com/pulumi/pulumi/pull/14548)

- [sdk/nodejs] Add TypeScript definitions for the grpc and protobuf generated code.
  [#14415](https://github.com/pulumi/pulumi/pull/14415)


### Bug Fixes

- [auto] Don't swallow error if EditDir is not found in ProgramTest.
  [#14695](https://github.com/pulumi/pulumi/pull/14695)

- [cli/display] Fix a panic in diff display when parsing YAML strings
  [#14710](https://github.com/pulumi/pulumi/pull/14710)

- [auto/python] Ensures that the project_settings has a main directory for inline programs in python
  [#14709](https://github.com/pulumi/pulumi/pull/14709)

- [engine] Error if a resource's parent is a skipped create.
  [#14672](https://github.com/pulumi/pulumi/pull/14672)

- [engine] Warn if SDKs are trying to use old RegisterResource style StackReferences.
  [#14678](https://github.com/pulumi/pulumi/pull/14678)

- [engine] Send resource inputs as inputs and state for Reads.
  [#14683](https://github.com/pulumi/pulumi/pull/14683)

- [engine] Engine now prefers stable plugin versions to pre-releases when no explict version is given.
  [#14700](https://github.com/pulumi/pulumi/pull/14700)

- [engine] Fix handling of delete failures for targeted destroys
  [#14735](https://github.com/pulumi/pulumi/pull/14735)

- [sdkgen] Return all bind diagnostics in sdk-gen rather than just the first.
  [#14661](https://github.com/pulumi/pulumi/pull/14661)

- [sdkgen/go] Fix compiling plain element type with plain maps
  [#14704](https://github.com/pulumi/pulumi/pull/14704)

- [sdkgen/go] Fix generating input collection types for enums when used from an array of map of enums
  [#14744](https://github.com/pulumi/pulumi/pull/14744)

- [backend/service] Service backend now validates snapshots are valid on load, same as the self managed backend. This can be disabled with --disable-integrity-checking.
  [#14046](https://github.com/pulumi/pulumi/pull/14046)

## 3.95.0 (2023-12-01)


### Features

- [cli/config] Include config values from ESC in `pulumi config`
  [#14560](https://github.com/pulumi/pulumi/pull/14560)

- [cli/config] Add commands for managing stack environments
  [#14628](https://github.com/pulumi/pulumi/pull/14628)

- [cli/config] Add a command to create an ESC environment from stack config
  [#14634](https://github.com/pulumi/pulumi/pull/14634)

- [sdk/go] add optional display name and tag fields to project templates
  [#14587](https://github.com/pulumi/pulumi/pull/14587)

- [sdk/nodejs] Enable resource imports for nodejs providers
  [#14668](https://github.com/pulumi/pulumi/pull/14668)

- [cli/plugin] Load policy packs in parallel on startup to reduce startup time
  [#14495](https://github.com/pulumi/pulumi/pull/14495)

- [sdkgen/dotnet] Added support for language specific settings for resources and support for overriding resource name in dotnet codegen
  [#14308](https://github.com/pulumi/pulumi/pull/14308)

- [sdkgen/{go,nodejs,python}] Resource methods with plain: true outputs can now return plain values without an Output wrapper. In particular, this feature enables resource methods to serve as explicit provider factories by returning preconfigured explicit providers.
  [#13592](https://github.com/pulumi/pulumi/pull/13592)


### Bug Fixes

- [auto/go] Fix a datarace in cloning git repos.
  [#14643](https://github.com/pulumi/pulumi/pull/14643)

- [auto/go] Fixes event stream lag on windows runtime
  [#14659](https://github.com/pulumi/pulumi/pull/14659)

- [engine] Engine now correctly handles any resource name.
  [#14107](https://github.com/pulumi/pulumi/pull/14107)

- [engine] Fix a panic in cancellation.
  [#14612](https://github.com/pulumi/pulumi/pull/14612)

- [engine] Fix root directory passed to langauge plugins when starting pulumi in a subfolder.
  [#14684](https://github.com/pulumi/pulumi/pull/14684)

- [sdkgen] Schemas now validate that 'urn' and 'id' are not used as resource output properties.
  [#14637](https://github.com/pulumi/pulumi/pull/14637)

- [sdkgen] Fixes marshalling the "plain" flag from object or resource properties
  [#14648](https://github.com/pulumi/pulumi/pull/14648)

- [yaml] Upgrade yaml to 1.4.3
  [#14693](https://github.com/pulumi/pulumi/pull/14693)

- [programgen/nodejs] Fix generated readFile function so that it includes the encoding and returns a string
  [#14633](https://github.com/pulumi/pulumi/pull/14633)

- [sdkgen/{dotnet,go,nodejs,python}] No longer writing out name and project from alias definitions into SDKs, only type
  [#14625](https://github.com/pulumi/pulumi/pull/14625)

- [sdk/go] Fix optional handling on nested props
  [#14629](https://github.com/pulumi/pulumi/pull/14629)

- [sdk/nodejs] Use local storage to track per stack error log count
  [#14702](https://github.com/pulumi/pulumi/pull/14702)

- [sdkgen/go] Fixes plain and optional properties for generated types for Go SDKs using generics
  [#14616](https://github.com/pulumi/pulumi/pull/14616)

- [sdkgen/go] Generate non-plain type variants for types used as inputs inside unions
  [#14679](https://github.com/pulumi/pulumi/pull/14679)

- [sdk/python] Introduces RuntimeError when we detect a cycle upon adding dependencies to the graph. Additionally adds "PULUMI_ERROR_ON_DEPENDENCY_CYCLES" as a new environment variable to control this behavior. Set to `False` to return to the previous behavior, which could potentially re-introduce infinite hangs for some programs.
  [#14597](https://github.com/pulumi/pulumi/pull/14597)

## 3.94.2 (2023-11-17)


### Features

- [cli/import] Generated import files from converter plugins omit empty optional fields.
  [#14574](https://github.com/pulumi/pulumi/pull/14574)


### Bug Fixes

- [yaml] Upgrade yaml to 1.4.2
  [#14603](https://github.com/pulumi/pulumi/pull/14603)

- [cli/engine] Fix an issue where the CLI could panic because of a newly introduced event
  [#14600](https://github.com/pulumi/pulumi/pull/14600)

- [sdkgen/go] Fix generics-only option for go missing ToOutput(...) methods
  [#14584](https://github.com/pulumi/pulumi/pull/14584)

## 3.94.1 (2023-11-16)


### Features

- [cli/display] Adds display when policy packs are being loaded
  [#14493](https://github.com/pulumi/pulumi/pull/14493)

- [sdk/dotnet] Update dotnet language host to 3.59.0.
  [#14577](https://github.com/pulumi/pulumi/pull/14577)


### Bug Fixes

- [engine] Fix ignore changes ignoring secret values.
  [#14565](https://github.com/pulumi/pulumi/pull/14565)

- [sdk/python] Use `typing.Dict` in type annotation instead of `dict`.
  [#14579](https://github.com/pulumi/pulumi/pull/14579)

## 3.94.0 (2023-11-14)


### Features

- [engine] `import` can now create empty component resource to use as the parent of other imported resources.
  [#14467](https://github.com/pulumi/pulumi/pull/14467)

- [engine] `import` can now import a parent resource in the same deployment as a child resource.
  [#14461](https://github.com/pulumi/pulumi/pull/14461)

- [engine] Import files no longer need parent URNs in the name table for resource being imported in the same file.
  [#14524](https://github.com/pulumi/pulumi/pull/14524)

- [cli/config] `config refresh` will now restore secret provider config from the last deployment.
  [#13900](https://github.com/pulumi/pulumi/pull/13900)

- [cli/new] Simplifies URL parsing for pulumi new zip
  [#14546](https://github.com/pulumi/pulumi/pull/14546)


### Bug Fixes

- [components/yaml] Upgrade yaml to 1.4.1
  [#14542](https://github.com/pulumi/pulumi/pull/14542)

- [engine] Ignore spurious error from Kubernetes providers DiffConfig method.
  [#14533](https://github.com/pulumi/pulumi/pull/14533)

- [sdk/python] Maintain old behavior for empty Kubernetes invoke results
  [#14535](https://github.com/pulumi/pulumi/pull/14535)

## 3.92.0 (2023-11-03)


### Features

- [auto] Allow shallow repository clones in NewLocalWorkspace
  [#14312](https://github.com/pulumi/pulumi/pull/14312)

- [cli] Add support for ESC file projection
  [#14447](https://github.com/pulumi/pulumi/pull/14447)

- [cli/new] Adds support for remote zip archive templates to pulumi new
  [#14443](https://github.com/pulumi/pulumi/pull/14443)

- [engine] Support {NAME} in http plugin download URLs.
  [#14435](https://github.com/pulumi/pulumi/pull/14435)

- [yaml] Update pulumi-yaml to 1.4.0
  [#14425](https://github.com/pulumi/pulumi/pull/14425)

- [auto/nodejs] Add `refresh` option for `up`
  [#14306](https://github.com/pulumi/pulumi/pull/14306)


### Bug Fixes

- [cli/new] Adds nested directory support to pulumi new .zip
  [#14473](https://github.com/pulumi/pulumi/pull/14473)

- [auto/nodejs] Pin @grpc/grpc-js to v1.9.6 to resolve automation-api hang in NodeJS.
  [#14445](https://github.com/pulumi/pulumi/pull/14445)

- [engine] Correctly propogate provider errors from DiffConfig.
  [#14436](https://github.com/pulumi/pulumi/pull/14436)

- [engine] Fix parsing of property paths such as "root.[1]" being returned from providers.
  [#14451](https://github.com/pulumi/pulumi/pull/14451)

- [programgen/go] Fix using inline invoke expressions inside resources, objects and arrays
  [#14484](https://github.com/pulumi/pulumi/pull/14484)

- [sdk/python] Fix error on empty invoke returns
  [#14470](https://github.com/pulumi/pulumi/pull/14470)

- [sdk/python] Fix traceback diagnostic from being printed when using Python dynamic providers
  [#14474](https://github.com/pulumi/pulumi/pull/14474)


### Miscellaneous

- [ci] Bump homebrew using pulumi's fork instead of pulumi-bot's
  [#14449](https://github.com/pulumi/pulumi/pull/14449)

- [ci] Additional fixes for the homebrew release job
  [#14482](https://github.com/pulumi/pulumi/pull/14482)

- [cli] Pull in fixes from esc v0.5.7
  [#14430](https://github.com/pulumi/pulumi/pull/14430)

## 3.91.1 (2023-10-27)


### Bug Fixes

- [cli/display] Fix misleading output in stack ls --json
  [#14309](https://github.com/pulumi/pulumi/pull/14309)

- [sdkgen/python] Fix regression where constructing ResourceArgs would fail if required arguments were missing.
  [#14427](https://github.com/pulumi/pulumi/pull/14427)

## 3.91.0 (2023-10-25)


### Features

- [cli] Adds a new `pulumi install` command which will install packages and plugins for a project.
  [#13081](https://github.com/pulumi/pulumi/pull/13081)


### Bug Fixes

- [engine] Fix generation of property paths in diff.
  [#14337](https://github.com/pulumi/pulumi/pull/14337)

## 3.90.1 (2023-10-24)


### Bug Fixes

- [cli/config] Don't crash on empty config values
  [#14328](https://github.com/pulumi/pulumi/pull/14328)

- [sdkgen/python] Fix issue calling nonexistent `_configure` method on external types
  [#14318](https://github.com/pulumi/pulumi/pull/14318)

- [sdkgen/python] Fix calling `_configure` with an Output value
  [#14321](https://github.com/pulumi/pulumi/pull/14321)

## 3.90.0 (2023-10-23)


### Features

- [auto/nodejs] Add support for the path option for config operations
  [#14305](https://github.com/pulumi/pulumi/pull/14305)

- [engine] Converters can return diagnostics from `ConvertState`.
  [#14135](https://github.com/pulumi/pulumi/pull/14135)


### Bug Fixes

- [cli] Tightened the parser for property paths to be less prone to typos
  [#14257](https://github.com/pulumi/pulumi/pull/14257)

- [engine] Fix handling of explicit providers and --target-dependents.
  [#14238](https://github.com/pulumi/pulumi/pull/14238)

- [engine] Fix automatic diffs comparing against output instead of input properties.
  [#14256](https://github.com/pulumi/pulumi/pull/14256)

- [sdkgen/dotnet] Fix codegen with nested modules.
  [#14297](https://github.com/pulumi/pulumi/pull/14297)

- [programgen/go] Fix codegen to correctly output pulumi.Array instead of pulumi.AnyArray
  [#14299](https://github.com/pulumi/pulumi/pull/14299)

- [cli/new] `pulumi new` now allows users to bypass existing project name checks.
  [#14081](https://github.com/pulumi/pulumi/pull/14081)

- [sdk/nodejs] Nodejs now supports unknown resource IDs.
  [#14137](https://github.com/pulumi/pulumi/pull/14137)

- [sdkgen/python] Fix `_configure` failing due to required args mismatch.
  [#14281](https://github.com/pulumi/pulumi/pull/14281)


### Miscellaneous

- [cli] Pull in fixes from esc v0.5.6
  [#14284](https://github.com/pulumi/pulumi/pull/14284)

- [protobuf] Add a config as property map field to RunRequest and pass that to the SDK
  [#14273](https://github.com/pulumi/pulumi/pull/14273)

- [sdk/python] updates grpcio dependency
  [#14259](https://github.com/pulumi/pulumi/pull/14259)

## 3.89.0 (2023-10-16)


### Features

- [engine] Old inputs are sent to provider Delete functions, as well as the old outputs.
  [#14051](https://github.com/pulumi/pulumi/pull/14051)


### Bug Fixes

- [engine] Fix a panic in the engine when same steps failed due to provider errors.
  [#14076](https://github.com/pulumi/pulumi/pull/14076)

- [engine] Engine is now more efficent about starting up provider processes, generally saving at least one process startup per deployment.
  [#14127](https://github.com/pulumi/pulumi/pull/14127)

- [programgen] Fixes panic when binding the signature of output-versioned invokes without input arguments
  [#14234](https://github.com/pulumi/pulumi/pull/14234)

- [sdkgen/python] Python SDK generation _configure now correctly handles original property names for resource arguments (i.e. user provides `propName` instead of `prop_name`).
  [#14235](https://github.com/pulumi/pulumi/pull/14235)

## 3.88.1 (2023-10-11)


### Bug Fixes

- [cli] allow unmarshalling nil as a config value.
  [#14149](https://github.com/pulumi/pulumi/pull/14149)

- [auto/nodejs] Remove unneeded SxS check for inline programs
  [#14154](https://github.com/pulumi/pulumi/pull/14154)


### Miscellaneous

- [cli] Pull in fixes from esc v0.5.2
  [#14155](https://github.com/pulumi/pulumi/pull/14155)

## 3.88.0 (2023-10-10)


### Features

- [engine] Add the new policy remediations feature.
  [#14080](https://github.com/pulumi/pulumi/pull/14080)

- [auto] Added a tracing span for plugin launch
  [#14100](https://github.com/pulumi/pulumi/pull/14100)

### Bug Fixes

- [cli/package] Fix a panic in get-mapping when not passing a provider name.
  [#14124](https://github.com/pulumi/pulumi/pull/14124)

- [engine] Engine will now error earlier if a deployment needs a bundled plugin that is missing.
  [#14103](https://github.com/pulumi/pulumi/pull/14103)

- [sdk/{go,nodejs,python}] Fix MockMonitor reporting DeletedWith wasn't supported
  [#14118](https://github.com/pulumi/pulumi/pull/14118)

- [programgen/python] Fix panic in python program-gen when rewriting index expressions
  [#14099](https://github.com/pulumi/pulumi/pull/14099)

## 3.87.0 (2023-10-06)


### Features

- [cli] Users can now set `PULUMI_DISABLE_AUTOMATIC_PLUGIN_ACQUISITION` to disable the engine trying to auto install missing plugins.
  [#14083](https://github.com/pulumi/pulumi/pull/14083)

- [pkg] Upgrade pulumi-java to v0.9.8

- [cli/import] Import converters will write out their intermediate import file for manual fixups if needed.
  [#14067](https://github.com/pulumi/pulumi/pull/14067)

- [sdkgen/go] Generate output-versioned invokes for functions without inputs
  [#13694](https://github.com/pulumi/pulumi/pull/13694)

- [sdk/python] Add `default` arg to `Config.get_secret`
  [#12279](https://github.com/pulumi/pulumi/pull/12279)


### Bug Fixes

- [cli] policy publish: default to default-org if possible
  [#14090](https://github.com/pulumi/pulumi/pull/14090)

- [cli] Fix a panic in `whoami` with tokens missing expected information.

- [engine] Calling RegisterResourceOutputs twice no longer panics and returns an error instead.
  [#14062](https://github.com/pulumi/pulumi/pull/14062)

- [engine] ComponentResources now emit resourceOutputEvent on Deletion. This fixes the time elapsed timer not ending when the resource is deleted.
  [#14061](https://github.com/pulumi/pulumi/pull/14061)

- [engine] Lifecycle tests shouldn't reuse a closed plugin host.
  [#14063](https://github.com/pulumi/pulumi/pull/14063)

- [engine] ctrl-c should cause Pulumi to send cancellation signal to providers
  [#14057](https://github.com/pulumi/pulumi/pull/14057)

- [engine] Fix a race condition in the engine access step event data.
  [#14049](https://github.com/pulumi/pulumi/pull/14049)

- [engine] Restore elided asset contents into returned inputs and state from Read operations

- [engine] `DISABLE_AUTOMATIC_PLUGIN_ACQUISITION` is respected for deployment operations now.
  [#14104](https://github.com/pulumi/pulumi/pull/14104)

- [programgen] `pulumi import` supports resources with duplicate names, it will fail if referenced as a provider/parent due to the ambiguity.
  [#13989](https://github.com/pulumi/pulumi/pull/13989)

- [programgen/dotnet] Fixes compiling an empty list of expressions from object properties
  [#14027](https://github.com/pulumi/pulumi/pull/14027)

## 3.86.0 (2023-09-26)


### Features

- [cli/about] `pulumi about` and `pulumi whoami` will now return information about the access token used to login to the service.
  [#13206](https://github.com/pulumi/pulumi/pull/13206)


### Bug Fixes

- [cli] Add filestate variables to `pulumi env`.
  [#14015](https://github.com/pulumi/pulumi/pull/14015)

- [cli] Include a newline in `pulumi whoami`'s output
  [#14025](https://github.com/pulumi/pulumi/pull/14025)

- [cli/import] `import --from=plugin` will now try to auto-install the plugin if missing.
  [#14048](https://github.com/pulumi/pulumi/pull/14048)

- [engine] Fix creation and modification timestamps sometimes not setting.
  [#14038](https://github.com/pulumi/pulumi/pull/14038)

- [engine] Fixes the engine using aliases from old deployments when writing out statefiles.

- [sdk/python] Resource property parameters are now runtime type checked to ensure they are a `Mapping` object.
  [#14030](https://github.com/pulumi/pulumi/pull/14030)

## 3.85.0 (2023-09-22)


### Features

- [engine] Provider mapping information lookups are now more efficient. Providers can also support multiple mappings.
  [#13975](https://github.com/pulumi/pulumi/pull/13975)

- [sdkgen/python] Generate output-versioned invokes for functions without inputs
  [#13685](https://github.com/pulumi/pulumi/pull/13685)


### Bug Fixes

- [sdkgen/dotnet] Fixes potential conflicts when generating resources called System
  [#14011](https://github.com/pulumi/pulumi/pull/14011)

- [cli/engine] Errors writing out snapshots now print error messages to be seen by users.
  [#14016](https://github.com/pulumi/pulumi/pull/14016)

- [sdk/go] Ensure Assets of AssetArchive are non-nil when creating and deserializing
  [#14007](https://github.com/pulumi/pulumi/pull/14007)

- [cli/new] Fix selector wrapping on narrow terminals.
  [#13979](https://github.com/pulumi/pulumi/pull/13979)

- [sdkgen/python] Fix error calling _configure when the value is None
  [#14014](https://github.com/pulumi/pulumi/pull/14014)

## 3.84.0 (2023-09-19)


### Features

- [engine] Program conversion plugins can now be passed extra arguments from `convert`.
  [#13973](https://github.com/pulumi/pulumi/pull/13973)

- [sdkgen/go] Support generating Go SDKs that use generic input and output types
  [#13828](https://github.com/pulumi/pulumi/pull/13828)


### Bug Fixes

- [cli/new] `pulumi new` no longer defaults to a project name of "pulum" if ran in a folder called "pulumi".
  [#13953](https://github.com/pulumi/pulumi/pull/13953)

## 3.83.0 (2023-09-15)


### Features

- [engine] pulumi-test-language can now be used to test language runtimes against a standard suite of tests.
  [#13705](https://github.com/pulumi/pulumi/pull/13705)


### Bug Fixes

- [cli] Fixes panic when default org is not set and no org is provided to org search
  [#13947](https://github.com/pulumi/pulumi/pull/13947)

- [engine] Fix aliases of parents tracking over partial deployments.
  [#13935](https://github.com/pulumi/pulumi/pull/13935)

- [sdkgen/python] Python sdkgen now correctly sets default values on dicts passed as resource arguments.
  [#13825](https://github.com/pulumi/pulumi/pull/13825)

## 3.82.1 (2023-09-12)


### Bug Fixes

- [cli/config] Allows org search for individual accounts
  [#13930](https://github.com/pulumi/pulumi/pull/13930)

- [sdkgen/{go,nodejs,python}] Fix a bug in marshalling enums across gRPC

- [cli/state] `pulumi state edit` now handles multi-part EDITOR env vars (i.e. `emacs -nw`).
  [#13922](https://github.com/pulumi/pulumi/pull/13922)

- [programgen/python] Fix deprecation warning triggering on ResourceArgs with default values.
  [#13890](https://github.com/pulumi/pulumi/pull/13890)

## 3.82.0 (2023-09-12)


### Features

- [cli] Adds `pulumi org search` and `pulumi org search ai` for Pulumi Insights in the CLI. These commands render a table containing all resources in a given organization matching the query provided.

  `-q <query>` will search for resources in the organization using a query provided in Pulumi Query Syntax.

  `-o <json|csv|yaml>` flag customizes the output.

  The `ai` command uses AI Assist to translate a natural language query into Pulumi Query Syntax.

  Default table output will show a count of displayed resources out of the total. Additional output includes the query run, a URL to view and explore search results in the Pulumi Console and the query, and the query run.

  Additional output is suppressed for non-table output formats such that they can be easily piped into other tools.

  The `--web` flag will open the search results in a default browser.
  [#13611](https://github.com/pulumi/pulumi/pull/13611)
  [#13879](https://github.com/pulumi/pulumi/pull/13879)
  [#13888](https://github.com/pulumi/pulumi/pull/13888)
  [#13846](https://github.com/pulumi/pulumi/pull/13846)

- [cli] Adds `pulumi ai` command - currently the only functionality in this group is `pulumi ai web`, which will open the Pulumi AI application in a default browser. An optional `--prompt/-p` flag can be provided with a query to pre-populate the search bar in the Pulumi AI application. By default, that prompt will be submitted automatically, but passing `--no-auto-submit` will prevent that.
  [#13808](https://github.com/pulumi/pulumi/pull/13808)
  [#13846](https://github.com/pulumi/pulumi/pull/13846)

- [engine] Support SDKs sending plugin checksums as part of resource requests.
  [#13789](https://github.com/pulumi/pulumi/pull/13789)


### Bug Fixes

- [cli/new] Fixes `pulumi policy new <template-name>` to not require `--yes` when run non-interactively.
  [#13902](https://github.com/pulumi/pulumi/pull/13902)

## 3.81.0 (2023-09-06)


### Features

- [cli] Pass args from import to state converters.
  [#13862](https://github.com/pulumi/pulumi/pull/13862)

- [cli/config] Removes PULUMI_DEV flag for org search
  [#13888](https://github.com/pulumi/pulumi/pull/13888)

- [sdkgen/python] Opting into pyproject.toml SDK generation no longer generates setup.py, but instead generates a standalone pyproject.toml that can be built with `python -m build .`
  [#13812](https://github.com/pulumi/pulumi/pull/13812)


### Bug Fixes

- [engine] Check for old resources first by URN and then aliases
  [#13883](https://github.com/pulumi/pulumi/pull/13883)

- [sdk/nodejs] Fix a possible panic in running NodeJS programs.
  [#13689](https://github.com/pulumi/pulumi/pull/13689)


### Miscellaneous

- [sdk/go] Support multi-errors built from errors.Join for RunFunc, Exit, and friends.
  [#13813](https://github.com/pulumi/pulumi/pull/13813)

- [sdk/go] Rename Join in pulumix to Flatten.
  [#13882](https://github.com/pulumi/pulumi/pull/13882)

## 3.80.0 (2023-08-31)


### Features

- [sdk/go] Add sdk/go/pulumix package with type-safe generics-based APIs to interact with Pulumi's core functionality.
  [#13509](https://github.com/pulumi/pulumi/pull/13509)

- [sdk/go] Built-in Pulumi types all satisfy `pulumix.Input[T]` for their underlying types.
  [#13509](https://github.com/pulumi/pulumi/pull/13509)

- [sdkgen/go] Generate types that are compatible with sdk/go/pulumix's type-safe APIs.
  [#13510](https://github.com/pulumi/pulumi/pull/13510)

- [sdkgen/{nodejs,python}] NodeJS and Python packages no longer running plugin install scripts on package install.
  [#13800](https://github.com/pulumi/pulumi/pull/13800)


### Bug Fixes

- [cli/new] Fix regression where `pulumi new -s org/project/stack` would fail if the project already exists.
  [#13786](https://github.com/pulumi/pulumi/pull/13786)

- [sdk/nodejs] Fix provider used for resource methods
  [#13796](https://github.com/pulumi/pulumi/pull/13796)


### Miscellaneous

- [cli] Some CLI prompts now support backspace, arrow keys, etc.
  [#13815](https://github.com/pulumi/pulumi/pull/13815)

- [sdk/go] Add cmdutil.TerminateProcessGroup to terminate processes gracefully.
  [#13792](https://github.com/pulumi/pulumi/pull/13792)

- [sdk/{go,nodejs,python}] Language plugins now clean up resources and exit cleanly on receiving SIGINT or CTRL_BREAK signals.
  [#13809](https://github.com/pulumi/pulumi/pull/13809)

## 3.79.0 (2023-08-25)


### Features

- [engine] Support runtime plugins returning plugin checksums from GetRequiredPlugins.
  [#13776](https://github.com/pulumi/pulumi/pull/13776)

- [sdkgen/go] Implement option to override the name of the generated internal/utilities module
  [#13749](https://github.com/pulumi/pulumi/pull/13749)


### Bug Fixes

- [engine] Fix panic when analyzer plugin is not found on PATH.
  [#13767](https://github.com/pulumi/pulumi/pull/13767)

- [programgen/go] Fixes go.mod version requirement
  [#13729](https://github.com/pulumi/pulumi/pull/13729)

- [sdk/nodejs] When using closure serializtion, lookup package.json up from current working directory up to parent directories recursively
  [#13770](https://github.com/pulumi/pulumi/pull/13770)


### Miscellaneous

- [pkg] Update pulumi-yaml (v1.2.1 -> v1.2.2) pulumi-java (v0.9.0 -> v0.9.6) pulumi-dotnet (v3.54.0 -> v3.56.1)
  [#13763](https://github.com/pulumi/pulumi/pull/13763)

- [sdk/python] Update grpc-io from 1.56.0 to 1.56.2
  [#13759](https://github.com/pulumi/pulumi/pull/13759)

## 3.78.1 (2023-08-11)


### Features

- [yaml] Update pulumi-yaml to 1.2.1.
  [#13712](https://github.com/pulumi/pulumi/pull/13712)


### Bug Fixes

- [engine] Fixes some synchronization in plugin shutdown to prevent panics on Ctrl-C.
  [#13682](https://github.com/pulumi/pulumi/pull/13682)

- [sdkgen/python] Fixes rendering v1.2.3-alpha.8 style of versions to valid PyPI versions when respectSchemaVersions option is set in sdkgen.
  [#13707](https://github.com/pulumi/pulumi/pull/13707)


### Miscellaneous

- [ci] Add preliminary support for GitHub's native merge queues.
  [#13681](https://github.com/pulumi/pulumi/pull/13681)

- [engine] Pass Loader gRPC target to converter plugins.
  [#13696](https://github.com/pulumi/pulumi/pull/13696)

- [sdk/go] Updates aws-sdk-go to 1.44.298 to enable support for sso-session link AWS profiles.
  [#13619](https://github.com/pulumi/pulumi/pull/13619)

## 3.78.0 (2023-08-09)


### Features

- [yaml] Update pulumi-yaml to 1.2.0.
  [#13674](https://github.com/pulumi/pulumi/pull/13674)

- [sdkgen/dotnet] Generate output-versioned invokes for functions without inputs.
  [#13669](https://github.com/pulumi/pulumi/pull/13669)

- [sdkgen/nodejs] Generate output-versioned invokes for functions without inputs.
  [#13678](https://github.com/pulumi/pulumi/pull/13678)

- [cli/package] New experimental "pack-sdk" command to pack an SDK into an artifact.
  [#13675](https://github.com/pulumi/pulumi/pull/13675)

- [cli/plugin] CLI will now warn when loading ambient plugins from $PATH.
  [#13670](https://github.com/pulumi/pulumi/pull/13670)


### Bug Fixes

- [programgen/dotnet] Fixes code generation of ForExpressions, both when creating a list or a dictionary.
  [#13620](https://github.com/pulumi/pulumi/pull/13620)

- [programgen/dotnet] Fixes list initializer for plain lists in resource properties.
  [#13630](https://github.com/pulumi/pulumi/pull/13630)

- [programgen/{go,nodejs}] Fix a bug in marshalling type refs across gRPC.
  [#13676](https://github.com/pulumi/pulumi/pull/13676)

- [programgen/nodejs] Fixes parseProxyApply to handle nested outputs within index expressions.
  [#13629](https://github.com/pulumi/pulumi/pull/13629)

- [sdk/nodejs] Fix finding the pulumi package when the runtime wasn't started in the project directory.
  [#13639](https://github.com/pulumi/pulumi/pull/13639)

- [cli/plugin] Improve error message during `pulumi plugin install` if the plugin is bundled with Pulumi.
  [#12575](https://github.com/pulumi/pulumi/pull/12575)


### Miscellaneous

- [sdkgen/nodejs] Remove the pluginVersion and pluginName options from nodejs schema options.
  [#13646](https://github.com/pulumi/pulumi/pull/13646)

## 3.77.1 (2023-08-05)


### Bug Fixes

- [cli] Revert warning about ambient plugins loaded from $PATH #13607.
  [#13657](https://github.com/pulumi/pulumi/pull/13657)

## 3.77.0 (2023-08-04)


### Features

- [programgen/dotnet] Fix typing for optional and complex config variables in main program
  [#13590](https://github.com/pulumi/pulumi/pull/13590)

- [cli/new] Support SSH-style Git URLs, including private template repositories for `pulumi new`
  [#13515](https://github.com/pulumi/pulumi/pull/13515)

- [sdk/nodejs] NodeJS programs will now warn that undefined values will not show as stack outputs.
  [#13608](https://github.com/pulumi/pulumi/pull/13608)

- [cli/plugin] CLI will now warn when loading ambient plugins from $PATH.
  [#13607](https://github.com/pulumi/pulumi/pull/13607)


### Bug Fixes

- [cli] Several fixes for `pulumi logs` including support for first-class providers, support for ambient credentials and improved error reporting.
  [#13588](https://github.com/pulumi/pulumi/pull/13588)

- [cli/state] Fix panic in `pulumi state edit` when no stack is selected.
  [#13638](https://github.com/pulumi/pulumi/pull/13638)

- [engine] Language plugins now defer schema loading to the engine via a gRPC interface.
  [#13605](https://github.com/pulumi/pulumi/pull/13605)

- [programgen/{dotnet,go,nodejs,python}] Normalize the declaration name of generated resource components
  [#13606](https://github.com/pulumi/pulumi/pull/13606)

- [sdk/python] `Output.from_input` now recurses into tuples.
  [#13603](https://github.com/pulumi/pulumi/pull/13603)

- [sdkgen] Fix bug binding provider schema where type default int values could not take integers.
  [#13599](https://github.com/pulumi/pulumi/pull/13599)

- [sdkgen/python] Fixes python external enum types missing the import reference to the external package.
  [#13584](https://github.com/pulumi/pulumi/pull/13584)


### Miscellaneous

- [sdk/go] Move some types to an internal package, re-exporting them from sdk/go/pulumi. This should have no meaningful effect on users of these APIs.
  [#13495](https://github.com/pulumi/pulumi/pull/13495)

- [sdk/go] Bump the minimum required versions of google.golang.org/genproto and google.golang.org/grpc.
  [#13593](https://github.com/pulumi/pulumi/pull/13593)

## 3.76.1 (2023-07-25)


### Bug Fixes

- [engine] Fix --target-dependents from targeting all resources with default providers.
  [#13560](https://github.com/pulumi/pulumi/pull/13560)

- [engine] Fix a panic when trying to construct a remote component with an explicit provider configured with unknown values during preview.
  [#13579](https://github.com/pulumi/pulumi/pull/13579)

- [programgen/go] Fix conflicting imports generated when two imported packages have the same name.
  [#13289](https://github.com/pulumi/pulumi/pull/13289)

- [programgen/nodejs] Fixes issue with javascript program generation where enums would incorrectly reference the package rather than the import alias.
  [#13546](https://github.com/pulumi/pulumi/pull/13546)

## 3.76.0 (2023-07-20)


### Features

- [cli/state] Adds `pulumi state edit` an experimental developer utility for manually editing state files.
  [#13462](https://github.com/pulumi/pulumi/pull/13462)

- [programgen] Allow binding unsupported range and collection types in non-strict mode for pulumi convert
  [#13459](https://github.com/pulumi/pulumi/pull/13459)

- [programgen/nodejs] Improve static typing of config variables in main program
  [#13496](https://github.com/pulumi/pulumi/pull/13496)

- [sdk/{go,nodejs,python}] Add support for reporting resource source positions
  [#13449](https://github.com/pulumi/pulumi/pull/13449)

- [sdk/{nodejs,python}] Support explicit providers for packaged components
  [#13282](https://github.com/pulumi/pulumi/pull/13282)


### Bug Fixes

- [cli/config] Pulumi no longer falls back on old config when config resolution fails (except for `pulumi destroy --stack <stack-name>` where the config may be unavailable).
  [#13511](https://github.com/pulumi/pulumi/pull/13511)

- [cli/new] Fix the use of uninitalized backend when running `new` with --generate-only. When --generate-only is set `new` will skip all checks that require the backend.
  [#13530](https://github.com/pulumi/pulumi/pull/13530)

- [engine] Fix alias resoloution when parent alieses where also aliased.
  [#13480](https://github.com/pulumi/pulumi/pull/13480)

- [engine] Validate URNs passed via ResourceOptions are valid.
  [#13531](https://github.com/pulumi/pulumi/pull/13531)

- [engine] Add a missing lock that could cause a concurrent map read/write panic.
  [#13532](https://github.com/pulumi/pulumi/pull/13532)

- [programgen/go] Fix panic in GenerateProject when version is not set in schema
  [#13488](https://github.com/pulumi/pulumi/pull/13488)

- [sdkgen/{go,nodejs}] Fix ReplaceOnChanges being dropped in Go and NodeJS codegen.
  [#13519](https://github.com/pulumi/pulumi/pull/13519)

- [programgen/nodejs] Fix interpolated strings used as keys of maps
  [#13514](https://github.com/pulumi/pulumi/pull/13514)

- [cli/plugin] Automatically install pulumiverse provider plugins during convert.
  [#13486](https://github.com/pulumi/pulumi/pull/13486)

- [cli/plugin] Fix lookup of side-by-side binaries when PULUMI_IGNORE_AMBIENT_PLUGINS is set.
  [#13521](https://github.com/pulumi/pulumi/pull/13521)

- [sdk/python] Move some global state to context state for parallel updates.
  [#13458](https://github.com/pulumi/pulumi/pull/13458)


### Miscellaneous

- [programgen] Consistently use the same non-strict bind options when applicable
  [#13479](https://github.com/pulumi/pulumi/pull/13479)

- [programgen] Propagate SkipRangeTypechecking option down to program components
  [#13493](https://github.com/pulumi/pulumi/pull/13493)

## 3.75.0 (2023-07-12)


### Features

- [programgen/{dotnet,go,nodejs,python}] Allow generating code for unknown invokes (tf data sources) in non-strict mode
  [#13448](https://github.com/pulumi/pulumi/pull/13448)

- [programgen/go] Adds explicit package versioning to Golang codegen
  [#13136](https://github.com/pulumi/pulumi/pull/13136)


### Bug Fixes

- [sdk/go] Fix downloading of unimported external plugins.
  [#13455](https://github.com/pulumi/pulumi/pull/13455)

- [cli/new] `pulumi new -s 'org/project/stack'` checks the specified organization for project existence rather than the currentUser.
  [#13234](https://github.com/pulumi/pulumi/pull/13234)

- [cli/new] When providing a `--stack` and `--name` to `pulumi new`, the project names must match before creating Pulumi.yaml.
  [#13250](https://github.com/pulumi/pulumi/pull/13250)

- [cli/plugin] Fix interpolation of vesion into http plugin source URLs.
  [#13447](https://github.com/pulumi/pulumi/pull/13447)

- [sdk/nodejs] Add dependency on @opentelemetry/instrumentation
  [#13278](https://github.com/pulumi/pulumi/pull/13278)

- [sdk/nodejs] Node.js dynamic providers mark serialized functions as secret if they capture any secrets
  [#13329](https://github.com/pulumi/pulumi/pull/13329)

- [sdk/python] Python dynamic provider serialized code is now saved to state as secret.
  [#13315](https://github.com/pulumi/pulumi/pull/13315)

## 3.74.0 (2023-06-30)


### Features

- [cli] Improve the CLI stack validation error message
  [#13285](https://github.com/pulumi/pulumi/pull/13285)

- [engine] Old inputs are sent to provider Diff and Update functions, as well as the old outputs.
  [#13139](https://github.com/pulumi/pulumi/pull/13139)

- [sdk/nodejs] Support loading package.json from parent directory. If `package.json` is not found in the Pulumi main directory, Pulumi recursively searches up the directory tree until it is found. If `package.json` provides a `main` field, per the [NPM spec](https://docs.npmjs.com/cli/v6/configuring-npm/package-json#main), that field is relative to the directory containing package.json.
  [#13273](https://github.com/pulumi/pulumi/pull/13273)

- [programgen/{nodejs,python}] Prefer output-versioned invokes in generated programs for nodejs and python
  [#13251](https://github.com/pulumi/pulumi/pull/13251)

- [cli/state] The upgrade command now prompts the user to supply project names for stacks for which the project name could not be automatically guessed.
  [#13078](https://github.com/pulumi/pulumi/pull/13078)

- [cli/state] Add interactive URN selection to `pulumi state {rename,unprotect,delete}`.
  [#13302](https://github.com/pulumi/pulumi/pull/13302)


### Bug Fixes

- [auto/nodejs] Adds a better error message for invalid NodeJS AutoAPI workDir.
  [#13275](https://github.com/pulumi/pulumi/pull/13275)

- [cli] Stack output on the console no longer escapes HTML characters inside JSON strings. This matches the behavior of the `--json` flag.
  [#13257](https://github.com/pulumi/pulumi/pull/13257)

- [engine] Engine marks outputs secret if an output of the same name is marked secret.
  [#13260](https://github.com/pulumi/pulumi/pull/13260)

- [sdkgen] Fix loading schemas from providers on PATH.
  [#13305](https://github.com/pulumi/pulumi/pull/13305)

- [cli/display] Print the summary event for previews that contain non-error level diagnostic messages.
  [#13264](https://github.com/pulumi/pulumi/pull/13264)

- [cli/display] Fix diffs sometimes not showing even in details view.
  [#13311](https://github.com/pulumi/pulumi/pull/13311)

- [cli/package] Fixes resolving plugins when they are not yet installed in plugin cache
  [#13283](https://github.com/pulumi/pulumi/pull/13283)

- [cli/state] Disallow renaming resources to invalid names that will corrupt the state.
  [#13254](https://github.com/pulumi/pulumi/pull/13254)

- [programgen/go] Fix aliasing package names using dashes when schema doesn't include go package info override
  [#13212](https://github.com/pulumi/pulumi/pull/13212)

- [programgen/go] Use raw string literals for long, multi-line strings.
  [#13249](https://github.com/pulumi/pulumi/pull/13249)

- [sdk/{go,nodejs,python}] Missing config error text includes "--secret" if requireSecret was used.
  [#13241](https://github.com/pulumi/pulumi/pull/13241)

- [sdkgen/nodejs] Fix isInstance methods for generated provider types.
  [#13265](https://github.com/pulumi/pulumi/pull/13265)


### Miscellaneous

- [pkg/testing] ProgramTest dropped the CoverProfile option as it's no longer necessary.
  [#13298](https://github.com/pulumi/pulumi/pull/13298)

- [sdk/nodejs] Update @grpc/grpc-js to 1.8.16.
  [#13237](https://github.com/pulumi/pulumi/pull/13237)

## 3.73.0 (2023-06-22)


### Features

- [programgen] Allow traversing unknown properties from resources when skipping resource type checking
  [#13180](https://github.com/pulumi/pulumi/pull/13180)


### Bug Fixes

- [backend/filestate] Fix auto-opt-in to project mode.
  [#13243](https://github.com/pulumi/pulumi/pull/13243)

- [cli] `pulumi convert` will now cleanup temporary pulumi-convert directories when the command is finished.
  [#13185](https://github.com/pulumi/pulumi/pull/13185)

- [cli] Fix Markdown formatting issues in command usage.
  [#13225](https://github.com/pulumi/pulumi/pull/13225)

- [cli] Fix `stack rm` removing config files for the wrong project.
  [#13227](https://github.com/pulumi/pulumi/pull/13227)

- [cli/config] No longer error on directory read permissions when searching for project files.
  [#13211](https://github.com/pulumi/pulumi/pull/13211)

- [cli/display] Fix diff display partially parsing JSON/YAML from strings.

- [cli/display] Fix large integers displaying in scientific notation.
  [#13209](https://github.com/pulumi/pulumi/pull/13209)

- [cli/display] Update summary is now correctly shown when `advisory` and `disabled` policy events are encountered.
  [#13218](https://github.com/pulumi/pulumi/pull/13218)

- [cli/display] Fix formatting bugs in display causing text like (MISSING) showing in output.
  [#13228](https://github.com/pulumi/pulumi/pull/13228)

- [cli/display] On Windows, make `pulumi state unprotect` command suggestion use double-quotes instead of single-quotes.
  [#13236](https://github.com/pulumi/pulumi/pull/13236)

- [cli/new] `pulumi new` now correctly supports numeric stack names.
  [#13220](https://github.com/pulumi/pulumi/pull/13220)

- [cli/new] Fix empty config values being added to the config file as part of `new`.
  [#13233](https://github.com/pulumi/pulumi/pull/13233)

- [cli/plugin] Fixes the output of plugin rm --yes command to explicitly say that plugins were removed
  [#13216](https://github.com/pulumi/pulumi/pull/13216)

- [engine] Fix wildcards in IgnoreChanges.
  [#13005](https://github.com/pulumi/pulumi/pull/13005)

- [engine] Fix ignoreChanges setting ignore array indexes to zero.
  [#13005](https://github.com/pulumi/pulumi/pull/13005)

- [sdk/nodejs] Write port to stdout as a string so Node doesn't colorize the output
  [#13204](https://github.com/pulumi/pulumi/pull/13204)

- [sdk/python] Allow tuples as Sequence input values to resources.
  [#13210](https://github.com/pulumi/pulumi/pull/13210)

- [sdkgen/python] Python SDK only prints a Function Invoke result's deprecation messages when using getters rather than on instantiation.
  [#13213](https://github.com/pulumi/pulumi/pull/13213)


### Miscellaneous

- [cli] Make no retry attempts for the Pulumi new version query. This should speed up the CLI in certain environments.
  [#13215](https://github.com/pulumi/pulumi/pull/13215)

## 3.72.2 (2023-06-17)


### Bug Fixes

- [cli/state] Fix panic caused by an invalid stack when a parent resource is renamed in the state. Now, parent references are also updated when the resource is renamed.
  [#13190](https://github.com/pulumi/pulumi/pull/13190)

## 3.72.1 (2023-06-16)


### Bug Fixes

- [cli] Revert go.cloud update to fixes issues with using azure object store and secrets.
  [#13184](https://github.com/pulumi/pulumi/pull/13184)

## 3.72.0 (2023-06-15)


### Features

- [cli] Don't warn about the CLI version being out of date on every run. The CLI will now only warn once a day, when it queries for the latest version.
  [#12660](https://github.com/pulumi/pulumi/pull/12660)

- [programgen/{dotnet,go,nodejs,python}] Extend SkipResourceTypechecking to allow generating unknown resources
  [#13172](https://github.com/pulumi/pulumi/pull/13172)

- [cli/package] Add a "get-mapping" command to query providers for their mapping information.
  [#13155](https://github.com/pulumi/pulumi/pull/13155)


### Bug Fixes

- [cli/config] `pulumi destroy` now sets the `encryptedkey` every run like the rest of the CLI commands.
  [#13168](https://github.com/pulumi/pulumi/pull/13168)

- [engine] Fix aliasing children
  [#12848](https://github.com/pulumi/pulumi/pull/12848)

- [sdk/nodejs] Fix Parent/NoParent aliases
  [#12848](https://github.com/pulumi/pulumi/pull/12848)

- [sdk/nodejs] Fixes uncaught rejections on the resource monitor terminating causing Automation API programs to exit prematurely.
  [#13070](https://github.com/pulumi/pulumi/pull/13070)


### Miscellaneous

- [backend/filestate] Add an option to the Upgrade operation allowing injection of an external source of project names for stacks where the project name could not be automatically determined.
  [#13077](https://github.com/pulumi/pulumi/pull/13077)

- [sdk/go] Adds `tokens.ValidateProjectName` to validate project names.
  [#13165](https://github.com/pulumi/pulumi/pull/13165)

## 3.71.0 (2023-06-12)


### Features

- [cli] Support for `pulumi convert --from terraform`

- [cli] Make convert errors more clear to users
  [#13126](https://github.com/pulumi/pulumi/pull/13126)

- [programgen/{dotnet,go}] Add support for the singleOrNone intrinsic
  [#13149](https://github.com/pulumi/pulumi/pull/13149)


### Bug Fixes

- [engine] Fix plugin installation when looking up new schemas.
  [#13140](https://github.com/pulumi/pulumi/pull/13140)

- [programgen] Fixes range scoping for PCL components
  [#13131](https://github.com/pulumi/pulumi/pull/13131)

- [programgen] Fixes panic when trying to convert a null literal to a string value
  [#13138](https://github.com/pulumi/pulumi/pull/13138)

- [sdkgen/dotnet] sdkgen no longer sets the UseSharedCompilation project setting.
  [#13146](https://github.com/pulumi/pulumi/pull/13146)

- [programgen/python] Fixes python panic when emiting code for index expressions that aren't typechecked
  [#13137](https://github.com/pulumi/pulumi/pull/13137)

- [sdkgen/python] Fixes python always printing input deprecation messages.
  [#13141](https://github.com/pulumi/pulumi/pull/13141)

## 3.70.0 (2023-06-08)


### Features

- [cli] 'convert' now defaults to be more leniant about program correctness, old behaviour can be toggled back on with --strict.
  [#13120](https://github.com/pulumi/pulumi/pull/13120)

- [engine] DeletedWith ResourceOption is now inherited from its parent across SDKs.
  [#12572](https://github.com/pulumi/pulumi/pull/12572)

- [engine] Add 'pulumi:tags' config option to set stack tags.
  [#12856](https://github.com/pulumi/pulumi/pull/12856)

- [pkg] Upgrade pulumi-java to v0.9.4.
  [#13121](https://github.com/pulumi/pulumi/pull/13121)

- [programgen/nodejs] Allow output variables to have the same identifier as other program nodes
  [#13115](https://github.com/pulumi/pulumi/pull/13115)

- [sdk/nodejs] Add support for asynchronous mock implementations


### Bug Fixes

- [cli/new] Escape special characters in project description
  [#13122](https://github.com/pulumi/pulumi/pull/13122)

- [engine] Fixes a bug where targeted previews would error on deletes of targeted resources.
  [#13010](https://github.com/pulumi/pulumi/pull/13010)

- [programgen/dotnet] Only await task-returning invokes in dotnet program-gen
  [#13092](https://github.com/pulumi/pulumi/pull/13092)

- [programgen/{dotnet,go}] Do not error out when generaing not yet implemented ForExpressions
  [#13083](https://github.com/pulumi/pulumi/pull/13083)

- [cli/plugin] Language plugins respect PULUMI_IGNORE_AMBIENT_PLUGINS.
  [#13086](https://github.com/pulumi/pulumi/pull/13086)

- [programgen/go] Fix conversion of programs with components for Go.
  [#13037](https://github.com/pulumi/pulumi/pull/13037)

- [programgen/go] Fix panic in go program-gen when encountering splat expressions
  [#13116](https://github.com/pulumi/pulumi/pull/13116)

- [programgen/{go,nodejs}] Fix a panic in diagnostics from go/nodejs project generation.
  [#13084](https://github.com/pulumi/pulumi/pull/13084)

- [programgen/nodejs] Only await promise-returning invokes in typescript program-gen
  [#13085](https://github.com/pulumi/pulumi/pull/13085)

## 3.69.0 (2023-06-01)


### Features

- [auto/python] Add support for the path option for config operations
  [#13052](https://github.com/pulumi/pulumi/pull/13052)

- [cli] Replace heap profiles with allocation profiles and add a flag, --memprofilerate, to control the sampling rate. --memprofilerate behaves like the -memprofilerate flag to `go test`; set it to "1" to profile every allocation site.
  [#13026](https://github.com/pulumi/pulumi/pull/13026)

- [cli] The convert and import commands will try to install plugins needed for correct conversions.
  [#13046](https://github.com/pulumi/pulumi/pull/13046)

- [cli/plugin] Plugin install auto-fills the download URL for some known third-party plugins.
  [#13020](https://github.com/pulumi/pulumi/pull/13020)

- [engine] Provider plugins are now loaded as needed, not at startup based on old state information.
  [#12657](https://github.com/pulumi/pulumi/pull/12657)

- [programgen] Include the component source directory in diagnostics when reporting PCL errors
  [#13017](https://github.com/pulumi/pulumi/pull/13017)

- [programgen/{nodejs,python}] Implement singleOrNone intrinsic
  [#13032](https://github.com/pulumi/pulumi/pull/13032)

- [sdkgen/python] Generate a pyproject.toml file. This enables Python providers to build Wheels per PEP 621
  [#12805](https://github.com/pulumi/pulumi/pull/12805)


### Bug Fixes

- [backend] Fixes a bug where Resource instances as stack exports got printed as if it had diff in the end steps
  [#12261](https://github.com/pulumi/pulumi/pull/12261)

- [engine] Fix --replace behavior to be not considered a targeted update (where only --replace resources would be targeted).
  [#13011](https://github.com/pulumi/pulumi/pull/13011)

- [backend/filestate] Fix the project filter when listing stacks from new stores that support per-project stack references.
  [#12994](https://github.com/pulumi/pulumi/pull/12994)

- [backend/filestate] Fix stack rename renaming projects for the self-managed backend.
  [#13047](https://github.com/pulumi/pulumi/pull/13047)

- [programgen/go] Do not error when generated Go code cannot be formatted
  [#13053](https://github.com/pulumi/pulumi/pull/13053)

- [cli/plugin] Fixes PULUMI_DEBUG_GRPC to surface provider errors
  [#12984](https://github.com/pulumi/pulumi/pull/12984)

- [sdkgen/go] For properties with environment variable defaults, differentiate between unset environment variables and empty.
  [#12976](https://github.com/pulumi/pulumi/pull/12976)

- [sdkgen/go] When a property has an environment variable default, and the environment variable is not set, sdkgen would incorrectly set it to the zero value of that property. Fixes by only setting the property if the environment variable is set.
  [#12976](https://github.com/pulumi/pulumi/pull/12976)

- [sdkgen/go] Fix versioned typerefs being marshalled across code generator RPCs.
  [#13006](https://github.com/pulumi/pulumi/pull/13006)

## 3.68.0 (2023-05-18)


### Features

- [backend/service] Improve memory consumption and decrease CPU time required when using snapshot patching
  [#12962](https://github.com/pulumi/pulumi/pull/12962)


### Bug Fixes

- [engine] Step generation now uses old inputs for untargeted resources and does not send current inputs to `Check()` on providers.
  [#12973](https://github.com/pulumi/pulumi/pull/12973)

- [sdk/go] Fix regression disallowing placing a Pulumi program in a subdirectory of a Go module.
  [#12967](https://github.com/pulumi/pulumi/pull/12967)

- [programgen/nodejs] Allow iterating dynamic entries in TypeScript
  [#12961](https://github.com/pulumi/pulumi/pull/12961)

## 3.67.1 (2023-05-15)


### Features

- [programgen/go] Module support as component resources
  [#12840](https://github.com/pulumi/pulumi/pull/12840)


### Bug Fixes

- [engine] Non-targeted resources are now added to internal update plans fixing a bug where the step_executor would error due to missing resources in the plan.
  [#12939](https://github.com/pulumi/pulumi/pull/12939)

- [programgen] Fix stack overflow panic when pretty printing recursive types
  [#12866](https://github.com/pulumi/pulumi/pull/12866)

- [sdk/nodejs] Revert recursive package.json lookup.
  [#12944](https://github.com/pulumi/pulumi/pull/12944)


### Miscellaneous

- [sdk/go] testing.Environment now tolerates errors in deleting the test environment.
  [#12927](https://github.com/pulumi/pulumi/pull/12927)

- [sdk/nodejs] Replaces empty interfaces with type aliases. Empty interfaces are equivalent to their supertype; this change expresses these type definitions using type aliases instead of interface extention to provide better clarity. This change will not affect type-checking.
  [#12865](https://github.com/pulumi/pulumi/pull/12865)

## 3.67.0 (2023-05-11)


### Features

- [sdk/nodejs] Support loading package.json from parent directory. If `package.json` is not found in the Pulumi main directory, Pulumi recursively searches up the directory tree until it is found. If `package.json` provides a `main` field, per the [NPM spec](https://docs.npmjs.com/cli/v6/configuring-npm/package-json#main), that field is relative to the directory containing package.json.
  [#12759](https://github.com/pulumi/pulumi/pull/12759)


### Bug Fixes

- [build] Fixes race condition in building Go sdk.
  [#12821](https://github.com/pulumi/pulumi/pull/12821)

- [cli] Convert to PCL will recover from panics in program binding.
  [#12827](https://github.com/pulumi/pulumi/pull/12827)

- [engine] Fix bug with targeting and plans where root stack resource and target-replaces were not being marked targeted.
  [#12834](https://github.com/pulumi/pulumi/pull/12834)

- [engine] Fix the engine trying to install the pulumi-resource-pulumi plugin which is builtin.
  [#12858](https://github.com/pulumi/pulumi/pull/12858)

- [programgen] Allow null literal as a default value for config variables
  [#12817](https://github.com/pulumi/pulumi/pull/12817)

- [programgen] Fix panic on component type traversal
  [#12828](https://github.com/pulumi/pulumi/pull/12828)

- [sdk/python] Fix hang due to component children cycles
  [#12855](https://github.com/pulumi/pulumi/pull/12855)


### Miscellaneous

- [sdk/nodejs] With Node14 sunset on April 30, the minimum version of Node is now Node 16.
  [#12648](https://github.com/pulumi/pulumi/pull/12648)

## 3.66.0 (2023-05-03)


### Features

- [cli] `convert` now prints all diagnostics from program conversion
  [#12808](https://github.com/pulumi/pulumi/pull/12808)

- [programgen/nodejs] Support range expressions that are of type output
  [#12749](https://github.com/pulumi/pulumi/pull/12749)

- [programgen/python] Support range expressions that are of type output
  [#12804](https://github.com/pulumi/pulumi/pull/12804)


### Bug Fixes

- [cli] Fix destroy without project file.
  [#12766](https://github.com/pulumi/pulumi/pull/12766)

- [engine] Fix bug where non-default providers are created even when not specified as a target.
  [#12628](https://github.com/pulumi/pulumi/pull/12628)


### Miscellaneous

- [backend/filestate] Improve performance of project-existence check.
  [#12798](https://github.com/pulumi/pulumi/pull/12798)

## 3.65.1 (2023-04-27)


### Bug Fixes

- [backend/filestate] Revert change causing `provided project name "" doesn't match Pulumi.yaml` error
  [#12761](https://github.com/pulumi/pulumi/pull/12761)

## 3.65.0 (2023-04-26)


### Features

- [auto/nodejs] Add `excludeProtected` option for `destroy`
  [#12734](https://github.com/pulumi/pulumi/pull/12734)

- [auto/nodejs] Add `refresh` option for `preview`
  [#12743](https://github.com/pulumi/pulumi/pull/12743)

- [cli] Speed up conversion mapping lookups for the common case of Pulumi names matching external ecosystem names.
  [#12711](https://github.com/pulumi/pulumi/pull/12711)

- [engine] Support propagating more resource options to packaged components.
  [#12682](https://github.com/pulumi/pulumi/pull/12682)

- [cli/display] Pulumi CLI can now display messages provided by the service.
  [#12671](https://github.com/pulumi/pulumi/pull/12671)

- [sdk/go] Support new options on packaged components (MLCs), including: AdditionalSecretOutputs, Timeouts, DeletedWith, DeleteBeforeReplace, IgnoreChanges, ReplaceOnChanges, and RetainOnDelete.
  [#12701](https://github.com/pulumi/pulumi/pull/12701)

- [sdk/go] Support vendored dependencies for Pulumi programs.
  [#12727](https://github.com/pulumi/pulumi/pull/12727)


### Bug Fixes

- [cli] Fix destroy without project file.
  [#12728](https://github.com/pulumi/pulumi/pull/12728)

- [programgen] Allow using option(T) in range expressions
  [#12717](https://github.com/pulumi/pulumi/pull/12717)

- [sdk/go] Ensure that dependency searches happen in the Pulumi program directory.
  [#12732](https://github.com/pulumi/pulumi/pull/12732)

- [pkg/testing] Fix failure in writing a package.json for test overrides.
  [#12700](https://github.com/pulumi/pulumi/pull/12700)


### Miscellaneous

- [pkg/testing] ProgramTest now supports --exclude-protected during stack cleanup.
  [#12699](https://github.com/pulumi/pulumi/pull/12699)

## 3.64.0 (2023-04-18)


### Features

- [cli/display] Adds an indicator for resources that are being deleted/replaced with `retainOnDelete` set as well as an itemized warning.
  [#12157](https://github.com/pulumi/pulumi/pull/12157)

- [backend/{filestate,service}] Add more information to `pulumi stack history` (Update CLI Args, Environment Variables, Pulumi Version, OS, Architecture).
  [#12574](https://github.com/pulumi/pulumi/pull/12574)


### Bug Fixes

- [pkg/testing] deploytest: Fix nil custom timeouts and timeouts smaller than a minute being ignored.
  [#12681](https://github.com/pulumi/pulumi/pull/12681)

- [programgen] Do not panic when PCL attribute type or PCL resource variable type isn't fully bound
  [#12661](https://github.com/pulumi/pulumi/pull/12661)

- [sdk/go] Fixed NewResourceOptions dropping MLC dependencies from the options preview.
  [#12683](https://github.com/pulumi/pulumi/pull/12683)

- [programgen/nodejs] Linearize component resource nodes
  [#12676](https://github.com/pulumi/pulumi/pull/12676)

- [sdk/python] Fix component resources not correctly propagating the `provider` option to their children.
This is a re-application of #12292, which was previously reverted in #12522.

  [#12639](https://github.com/pulumi/pulumi/pull/12639)

- [sdk/python] Fix multi-language components dropping the `provider` option intended for their descendants.
  [#12639](https://github.com/pulumi/pulumi/pull/12639)

- [sdkgen/python] Fix referencing local types with a different package name
  [#12669](https://github.com/pulumi/pulumi/pull/12669)


### Miscellaneous

- [pkg] Bump pulumi-terraform-bridge
  [#12625](https://github.com/pulumi/pulumi/pull/12625)

- [programgen] Do not panic when the type of PCL local variable isn't known
  [#12670](https://github.com/pulumi/pulumi/pull/12670)

## 3.63.0 (2023-04-12)


### Bug Fixes

- [cli/config] Fix config set-all not saving secret provider configuration.
  [#12643](https://github.com/pulumi/pulumi/pull/12643)

- [cli/display] Fix a panic when diffing empty archives.
  [#12656](https://github.com/pulumi/pulumi/pull/12656)

- [programgen] Suppport the `any` type in config and outputs.
  [#12619](https://github.com/pulumi/pulumi/pull/12619)

- [sdk/go] Fix hang due to component children cycles
  [#12516](https://github.com/pulumi/pulumi/pull/12516)

- [sdk/nodejs] Fix hang due to component children cycles
  [#12515](https://github.com/pulumi/pulumi/pull/12515)

- [sdk/python] Fix hang due to component children cycles
  [#12462](https://github.com/pulumi/pulumi/pull/12462)


### Miscellaneous

- [backend/filestate] Propagate request context to external call sites.
  [#12638](https://github.com/pulumi/pulumi/pull/12638)

## 3.62.0 (2023-04-06)


### Features

- [yaml] Updates Pulumi YAML to v1.1.0.
  [#12612](https://github.com/pulumi/pulumi/pull/12612)

## 3.61.1 (2023-04-06)


### Features

- [programgen/python] Impleneted python program-gen for PCL components
  [#12555](https://github.com/pulumi/pulumi/pull/12555)


### Bug Fixes

- [programgen/{nodejs,python}] Fixes the type signature of PCL function "entries" to return list of key-value pair objects
  [#12607](https://github.com/pulumi/pulumi/pull/12607)

- [cli/package] Fix bug in `package get-schema` subcommand caused it to bail on certain providers.
  [#12459](https://github.com/pulumi/pulumi/pull/12459)

- [cli/state] Fixes panic when renaming providers in `pulumi state rename`.
  [#12599](https://github.com/pulumi/pulumi/pull/12599)

## 3.61.0 (2023-04-03)


### Features

- [backend/filestate] Add support for project-scoped stacks.
  Newly initialized backends will automatically use this mode.
  Set PULUMI_SELF_MANAGED_STATE_LEGACY_LAYOUT=1 to opt-out of this.
  This mode needs write access to the root of the .pulumi directory;
  if you're using a cloud storage, be sure to update your ACLs.

  [#12437](https://github.com/pulumi/pulumi/pull/12437)

- [cli/state] Add 'upgrade' subcommand to upgrade a Pulumi self-managed state to use project layout.
  [#12438](https://github.com/pulumi/pulumi/pull/12438)


### Bug Fixes

- [cli/display] Fix a bug in the interactive update tree display where small terminals would cause the Pulumi CLI to panic.
  [#12571](https://github.com/pulumi/pulumi/pull/12571)

- [sdkgen/dotnet] Fix a whitespace error in generated .csproj files.
  [#12577](https://github.com/pulumi/pulumi/pull/12577)


### Miscellaneous

- [backend/filestate] Print a warning if a project-scoped backend has non-project stacks in it.
Disable this warning by setting PULUMI_SELF_MANAGED_STATE_NO_LEGACY_WARNING=1.

  [#12437](https://github.com/pulumi/pulumi/pull/12437)

## 3.60.1 (2023-03-30)


### Features

- [sdkgen/python] In codegen, use 3.7 as a default if not provided.
  [#12287](https://github.com/pulumi/pulumi/pull/12287)


### Bug Fixes

- [backend/filestate] Don't write a state metadata file for legacy layouts.
This should prevent permissioning issues for users
with tight access control to the storage backend.

  [#12537](https://github.com/pulumi/pulumi/pull/12537)

- [docs] Fix filename clashes between resources and functions on case-insensitive filesystems in docsgen.
  [#12453](https://github.com/pulumi/pulumi/pull/12453)

- [engine] Fix updating a resource from a component to custom resource.
  [#12561](https://github.com/pulumi/pulumi/pull/12561)

- [engine] Revert PR moving deletedWith inheritance logic to the engine as `get` resources and packaged components are incompatible.
  [#12564](https://github.com/pulumi/pulumi/pull/12564)

- [sdk] Fix multiplied retries when downloading plugins.
  [#12504](https://github.com/pulumi/pulumi/pull/12504)

- [auto/go] Added support for the path option for config operations
  [#12265](https://github.com/pulumi/pulumi/pull/12265)


### Miscellaneous

- [backend/filestate] Rename state metadata file from .pulumi/Pulumi.yaml to .pulumi/meta.yaml.
This is an internal detail to the self-managed backend's storage format
intended to avoid confusion with Pulumi project files,
and should not affect most users.

  [#12538](https://github.com/pulumi/pulumi/pull/12538)

## 3.60.0 (2023-03-27)


### Features

- [engine] Enhances the state schema to track fields `Created`, `Modified` per each resource. The timestamp is captured in RFC3339. It pertains to timestamps of state modification done by the engine.
  [#12082](https://github.com/pulumi/pulumi/pull/12082)

- [engine] DeletedWith ResourceOption is now inherited from its parent across SDKs.
  [#12446](https://github.com/pulumi/pulumi/pull/12446)

- [programgen/{dotnet,nodejs}] Object-typed config variables for components
  [#12488](https://github.com/pulumi/pulumi/pull/12488)


### Bug Fixes

- [sdk] common: Fix extraneous backoff during retries.
  [#12502](https://github.com/pulumi/pulumi/pull/12502)

- [sdkgen/dotnet] respectSchemaVersion now writes the package version to the .csproj file.
  [#12518](https://github.com/pulumi/pulumi/pull/12518)

- [sdk/python] Revert #12292 to unbreak some users.
  [#12522](https://github.com/pulumi/pulumi/pull/12522)

- [sdkgen/{dotnet,go,nodejs,python}] Add respectSchemaVersion to schema.
  [#12511](https://github.com/pulumi/pulumi/pull/12511)

## 3.59.1 (2023-03-24)


### Bug Fixes

- [sdk] Make default logger thread-safe.
  [#12485](https://github.com/pulumi/pulumi/pull/12485)

- [sdk/go] Track rehydrated components as dependencies.
  [#12494](https://github.com/pulumi/pulumi/pull/12494)

- [sdkgen/go] Fixes emission of dup types breaking Go compilation when chunking >500 helper types.
  [#12484](https://github.com/pulumi/pulumi/pull/12484)


### Miscellaneous

- [cli] Improve CLI upgrade instructions for macOS.
  [#12483](https://github.com/pulumi/pulumi/pull/12483)

## 3.59.0 (2023-03-22)


### Features

- [programgen] PCL program.WriteSource(afero.Fs) writes the full directory tree of PCL source files.
  [#12428](https://github.com/pulumi/pulumi/pull/12428)

- [programgen/{dotnet,go,nodejs,python}] Implement description as comments or docstring for config variables in program-gen
  [#12464](https://github.com/pulumi/pulumi/pull/12464)

- [programgen/{dotnet,nodejs}] Component resources implementation including nested components
  [#12398](https://github.com/pulumi/pulumi/pull/12398)

- [backend/service] Add "--teams" flag to assign team name to stack during init
  [#11974](https://github.com/pulumi/pulumi/pull/11974)


### Bug Fixes

- [auto/go] Fix memory leak in stack.Up() in Automation API.
  [#12475](https://github.com/pulumi/pulumi/pull/12475)

- [auto/{go,nodejs,python}] Fix calling WhoAmI against pre 3.58 CLIs.
  [#12466](https://github.com/pulumi/pulumi/pull/12466)

- [engine] Fixed automatic plugin downloads for third-party plugins.
  [#12441](https://github.com/pulumi/pulumi/pull/12441)

- [programgen/python] Fix handling of reserved words in imports.
  [#12447](https://github.com/pulumi/pulumi/pull/12447)


### Miscellaneous

- [ci] Bumps python version in matrix to 3.11
  [#11238](https://github.com/pulumi/pulumi/pull/11238)

## 3.58.0 (2023-03-15)


### Features

- [auto/go] Add WhoAmIDetails which includes user, url and organizations to Go Automation API
  [#12374](https://github.com/pulumi/pulumi/pull/12374)

- [auto/nodejs] Add url and organizations to WhoAmIResult for NodeJS Automation API
  [#12374](https://github.com/pulumi/pulumi/pull/12374)

- [auto/python] Add url and organizations to WhoAmIResult for Python Automation API
  [#12374](https://github.com/pulumi/pulumi/pull/12374)

- [cli] Add `--json` flag to `pulumi whoami` to emit output as JSON
  [#12374](https://github.com/pulumi/pulumi/pull/12374)

- [cli/display] Add a view in browser shortcut to the interactive display.
  [#12412](https://github.com/pulumi/pulumi/pull/12412)
  [#12380](https://github.com/pulumi/pulumi/pull/12380)

- [programgen/dotnet] PCL components and dotnet program-gen implementation
  [#12361](https://github.com/pulumi/pulumi/pull/12361)

- [programgen/{dotnet,go,nodejs,python}] Add "NotImplemented" PCL function intrinsic
  [#12409](https://github.com/pulumi/pulumi/pull/12409)

- [sdk/go] Adds `NewInvokeOptions` to preview the effect of a list of `InvokeOption` values.
  [#12128](https://github.com/pulumi/pulumi/pull/12128)


### Bug Fixes

- [cli/display] Do not treat single-line strings as YAML values
  [#12406](https://github.com/pulumi/pulumi/pull/12406)

- [sdk/go] Fixes an ID handling bug in provider_server Read implementation
  [#12410](https://github.com/pulumi/pulumi/pull/12410)

- [sdk/go] Fixes use of Provider option from parent resources with mismatched packages.
  [#12433](https://github.com/pulumi/pulumi/pull/12433)

## 3.57.1 (2023-03-09)


### Bug Fixes

- [cli/plugin] Fix sending empty tokens to GitHub API.
  [#12392](https://github.com/pulumi/pulumi/pull/12392)

## 3.57.0 (2023-03-08)


### Features

- [cli/display] Autoscroll the interactive display and support pgup/pgdown
  [#12363](https://github.com/pulumi/pulumi/pull/12363)

- [programgen] Support `options.retainOnDelete` on resources in PCL.
  [#12305](https://github.com/pulumi/pulumi/pull/12305)

- [sdkgen/dotnet] Update sdkgen to target dotnet 6.
  [#12333](https://github.com/pulumi/pulumi/pull/12333)

- [programgen/{dotnet,go,nodejs,python}] Adds support for generating RetainOnDelete options.
  [#12306](https://github.com/pulumi/pulumi/pull/12306)

- [auto/go] Enable programmatic tagging of stacks (Go only)
  [#12329](https://github.com/pulumi/pulumi/pull/12329)

- [auto/python] Enable programmatic tagging of stacks (Python only)
  [#12275](https://github.com/pulumi/pulumi/pull/12275)

- [sdk/go] Adds `NewResourceOptions` to preview the effect of a list of `ResourceOption` values.
  [#12124](https://github.com/pulumi/pulumi/pull/12124)

- [sdk/python] Added support for shimless Python plugins.
  [#12362](https://github.com/pulumi/pulumi/pull/12362)


### Bug Fixes

- [cli/display] Reorder options to handle pending creates. Users can now hold enter to select the clear option which should be more ergonomic.
  [#12375](https://github.com/pulumi/pulumi/pull/12375)

- [auto/{dotnet,go,nodejs,python}] Fix support for specifying a git commit for remote workspaces
  [#11716](https://github.com/pulumi/pulumi/pull/11716)

- [auto/go] Fetch commits before checkout
  [#12331](https://github.com/pulumi/pulumi/pull/12331)

- [auto/go] The various workspace load routines (e.g. LoadProject) are no longer singularly cached.
  [#12370](https://github.com/pulumi/pulumi/pull/12370)

- [sdk/go] Fixes overwrite of the Provider option by the Providers option due to ordering.
  [#12296](https://github.com/pulumi/pulumi/pull/12296)

- [auto/nodejs] Fixes issue with specifying a git username for remote workspaces
  [#12269](https://github.com/pulumi/pulumi/pull/12269)

- [sdk/python] Fixes Component Resources not correctly propagating the provider option to its children.
  [#12292](https://github.com/pulumi/pulumi/pull/12292)


### Miscellaneous

- [sdk/go] common/util/contract: Deprecate functions that don't accept printf-style arguments.
  [#12350](https://github.com/pulumi/pulumi/pull/12350)

## 3.56.0 (2023-03-02)


### Features

- [cli/display] Display now shows default colorized stacktraces in NodeJS.
  [#10410](https://github.com/pulumi/pulumi/pull/10410)

- [cli/plugin] Plugin download urls now support GitLab as a first class url schema. For example "gitlab://gitlab.com/43429536".
  [#12145](https://github.com/pulumi/pulumi/pull/12145)


### Bug Fixes

- [backend/service] Reduce retrieval-validation latency for update tokens
  [#12323](https://github.com/pulumi/pulumi/pull/12323)

- [sdk/go] Fix panic from attempting to create a resource with an uninitialized parent resource.
  [#12303](https://github.com/pulumi/pulumi/pull/12303)

- [cli/import] Fixes panic on incomplete resources in JSON file.
  [#12182](https://github.com/pulumi/pulumi/pull/12182)

- [sdk/nodejs] Cleanup temporary pulumi-node-pipes folders after running.
  [#12294](https://github.com/pulumi/pulumi/pull/12294)

- [sdk/nodejs] Fix stack outputs picking up co-located JSON files.
  [#12302](https://github.com/pulumi/pulumi/pull/12302)

- [cli/plugin] Remove temporary files from plugin downloads.
  [#12146](https://github.com/pulumi/pulumi/pull/12146)


### Miscellaneous

- [sdk/go] common/resource/testing: Returns strongly typed generators instead of `interface{}` generators.
  [#12197](https://github.com/pulumi/pulumi/pull/12197)

- [sdk/python] grpc 1.51.3 Python SDK contains native arm64 binaries (universal2)
  [#12313](https://github.com/pulumi/pulumi/pull/12313)

## 3.55.0 (2023-02-14)


### Features

- [cli] Remove the `[experimental] yes, using Update Plans` prompt.
  [#12135](https://github.com/pulumi/pulumi/pull/12135)

- [backend/filestate] pulumi login gs:// to support google oauth access tokens via environment variable for Google Cloud Storage backends
  [#12102](https://github.com/pulumi/pulumi/pull/12102)

- [sdk/go] Adds StackReference.GetOutputDetails to retrieve outputs from StackReferences as plain objects.
  [#12034](https://github.com/pulumi/pulumi/pull/12034)

- [sdk/nodejs] Adds StackReference.getOutputDetails to retrieve outputs from StackReferences as plain objects.
  [#12072](https://github.com/pulumi/pulumi/pull/12072)

- [sdk/python] Adds StackReference.get_output_details to retrieve outputs from StackReferences as plain objects.
  [#12071](https://github.com/pulumi/pulumi/pull/12071)


### Bug Fixes

- [cli] Fix verbose logging to filter secrets.
  [#12079](https://github.com/pulumi/pulumi/pull/12079)

- [engine] This fixes an issue where 'pulumi state delete ' would prompt the user to disambiguate between multiple resources in state with the same URN and proceed to delete all of them. With this change, dependency checks are performed only if the deletion will lead to no resources possessing the URN. The targetDependents flag will only target dependents if the deleted resource will orphan the dependents.
  [#12111](https://github.com/pulumi/pulumi/pull/12111)

- [engine] Fixed issue where pulumi displays multiline secrets when the newlines('
') are escaped.
  [#12140](https://github.com/pulumi/pulumi/pull/12140)

- [sdkgen/go] Prevent defaults from overriding set values.
  [#12099](https://github.com/pulumi/pulumi/pull/12099)


### Miscellaneous

- [pkg] Raise 'go' directive to 1.18.
  [#11807](https://github.com/pulumi/pulumi/pull/11807)

- [sdk/go] Raise 'go' directive to 1.18.
  [#11807](https://github.com/pulumi/pulumi/pull/11807)

## 3.54.0 (2023-02-06)


### Features

- [cli] Add `--shell` flag to `pulumi stack output` to print outputs as a shell script.
  [#11956](https://github.com/pulumi/pulumi/pull/11956)

- [cli] Add `--insecure` flag to `pulumi login` which disables https certificate checks
  [#9159](https://github.com/pulumi/pulumi/pull/9159)

- [programgen] Add a new `unsecret` intrinsic function to PCL.
  [#12026](https://github.com/pulumi/pulumi/pull/12026)

- [sdkgen/go] Go SDKs now use `errors.New` instead of `github.com/pkg/errors.New`.
  [#12046](https://github.com/pulumi/pulumi/pull/12046)


### Bug Fixes

- [auto] Add support for cloning from Azure DevOps
  [#12001](https://github.com/pulumi/pulumi/pull/12001)

- [sdkgen] Correctly error on resource using the reserved name "provider".
  [#11996](https://github.com/pulumi/pulumi/pull/11996)

- [sdk/python] Fix handling of Output keys in dicts passed to Output.from_input.
  [#11968](https://github.com/pulumi/pulumi/pull/11968)


### Miscellaneous

- [sdk/go] Delegate alias computation to the engine
  [#12025](https://github.com/pulumi/pulumi/pull/12025)

- [sdk/python] Delegate alias computation to the engine
  [#12015](https://github.com/pulumi/pulumi/pull/12015)

## 3.53.1 (2023-01-25)


### Bug Fixes

- [engine] Revert go-cloud upgrade to fix issues with Azure secrets.
  [#11984](https://github.com/pulumi/pulumi/pull/11984)
## v3.53.0 (2023-01-25)


### Features

- [auto/nodejs] Enable programmatic tagging of stacks (Nodejs only)
  [#11659](https://github.com/pulumi/pulumi/pull/11659)

- [sdk/go] Coerces output values in ApplyT calls if the types are equivalent.
  [#11903](https://github.com/pulumi/pulumi/pull/11903)

- [sdk/nodejs] Add optional / backwards compatible generic types to pulumi.dynamic.ResourceProvider.
  [#11881](https://github.com/pulumi/pulumi/pull/11881)


### Bug Fixes

- [auto/nodejs] Fix NodeJS automation api always setting the PULUMI_CONFIG environment variable.
  [#11943](https://github.com/pulumi/pulumi/pull/11943)

- [cli/display] Display text-based diff if yaml/json diff is semantically equal
  [#11803](https://github.com/pulumi/pulumi/pull/11803)

- [sdk/go] Fixes data race in provider plugin resulting in weakly typed secrets.
  [#11975](https://github.com/pulumi/pulumi/pull/11975)

- [sdk/nodejs] Fix handling of recursive symlinks in node_modules.
  [#11950](https://github.com/pulumi/pulumi/pull/11950)

## 3.52.1 (2023-01-19)


### Bug Fixes

- [engine] Fix launching non-Go plugins on Windows.
  [#11915](https://github.com/pulumi/pulumi/pull/11915)

## 3.52.0 (2023-01-18)


### Features

- [sdk/go] Allows users to discover if their program is being run with a mock monitor
  [#11788](https://github.com/pulumi/pulumi/pull/11788)

- [sdk/nodejs] Add support for custom naming of dynamic provider resource.
  [#11873](https://github.com/pulumi/pulumi/pull/11873)

- [sdkgen/{dotnet,nodejs}] Initial implementation of simplified invokes for dotnet and nodejs.
  [#11753](https://github.com/pulumi/pulumi/pull/11753)


### Bug Fixes

- [cli/display] Fixes #11864. Pulumi panics before main when Pulumi.yaml provider plugin does not have a path provided.
  [#11892](https://github.com/pulumi/pulumi/pull/11892)

- [sdk/{go,nodejs,python}] Fix DeletedWith resource option
  [#11883](https://github.com/pulumi/pulumi/pull/11883)

- [sdk/python] Fix a TypeError in Output.from_input.
  [#11852](https://github.com/pulumi/pulumi/pull/11852)

## 3.51.1 (2023-01-11)


### Features

- [sdk/go] Add JSONUnmarshal to go sdk.
  [#11745](https://github.com/pulumi/pulumi/pull/11745)

- [sdk/python] Add output json_loads using json.loads.
  [#11741](https://github.com/pulumi/pulumi/pull/11741)


### Bug Fixes

- [cli/new] Allow running inside new VCS repositories.
  [#11804](https://github.com/pulumi/pulumi/pull/11804)

- [auto/python] Fix issue specifying log_verbosity
  [#11778](https://github.com/pulumi/pulumi/pull/11778)

- [protobuf] Downstream implementers of the RPC server interfaces must embed UnimplementedServer structs or opt out of forward compatibility.
  [#11652](https://github.com/pulumi/pulumi/pull/11652)

## 3.51.0 (2023-01-04)

Happy New Years from the Pulumi team!  This is our first release of 2023, and we're very excited for all the things to come this year.

### Features

- [sdk/nodejs] Add output jsonParse using JSON.parse.
  [#11735](https://github.com/pulumi/pulumi/pull/11735)

## 3.50.1 (2022-12-21)


### Bug Fixes

- [cli/display] Fix flickering in the interactive display
  [#11695](https://github.com/pulumi/pulumi/pull/11695)

- [cli/plugin] Fix check of executable bits on Windows.
  [#11692](https://github.com/pulumi/pulumi/pull/11692)

- [codegen] Revert change to codegen schema spec.
   [#11701](https://github.com/pulumi/pulumi/pull/11701)

## 3.50.0 (2022-12-19)

We're approaching the end of 2022, and this is the final minor release scheduled for the year! 🎸
Thank you very much to our wonderful community for your many contributions! ❤️

### Features

- [auto/{go,nodejs,python}] Adds SkipInstallDependencies option for Remote Workspaces
  [#11674](https://github.com/pulumi/pulumi/pull/11674)

- [ci] GitHub release artifacts are now signed using [cosign](https://github.com/sigstore/cosign) and signatures are uploaded to the [Rekor transparency log](https://rekor.tlog.dev/).
  [#11310](https://github.com/pulumi/pulumi/pull/11310)

- [cli] Adds a flag that allows user to set the node label as the resource name instead of full URN in the stack graph
  [#11383](https://github.com/pulumi/pulumi/pull/11383)

- [cli] pulumi destroy --remove will now delete the stack config file
  [#11394](https://github.com/pulumi/pulumi/pull/11394)

- [cli] Allow rotating the encrpytion key for cloud secrets.
  [#11554](https://github.com/pulumi/pulumi/pull/11554)

- [cli/{config,new,package}] Preserve comments on editing of project and config files.
  [#11456](https://github.com/pulumi/pulumi/pull/11456)

- [sdk/dotnet] Add Output.JsonSerialize using System.Text.Json.
  [#11556](https://github.com/pulumi/pulumi/pull/11556)

- [sdk/go] Add JSONMarshal to go sdk.
  [#11609](https://github.com/pulumi/pulumi/pull/11609)

- [sdkgen/{dotnet,nodejs}] Initial implementation of simplified invokes for dotnet and nodejs.
  [#11418](https://github.com/pulumi/pulumi/pull/11418)

- [sdk/nodejs] Delegates alias computation to engine for Node SDK
  [#11206](https://github.com/pulumi/pulumi/pull/11206)

- [sdk/nodejs] Emit closure requires in global scope for improved cold start on Lambda
  [#11481](https://github.com/pulumi/pulumi/pull/11481)

- [sdk/nodejs] Add output jsonStringify using JSON.stringify.
  [#11605](https://github.com/pulumi/pulumi/pull/11605)

- [sdk/python] Add json_dumps to python sdk.
  [#11607](https://github.com/pulumi/pulumi/pull/11607)


### Bug Fixes

- [backend/service] Fixes out-of-memory issues when using PULUMI_OPTIMIZED_CHECKPOINT_PATCH protocol
  [#11666](https://github.com/pulumi/pulumi/pull/11666)

- [cli] Improve performance of convert to not try and load so many provider plugins.
  [#11639](https://github.com/pulumi/pulumi/pull/11639)

- [programgen] Don't panic on some empty objects
  [#11660](https://github.com/pulumi/pulumi/pull/11660)

- [cli/display] Fixes negative durations on update display.
  [#11631](https://github.com/pulumi/pulumi/pull/11631)

- [programgen/go] Check for optional/ Ptr types within Union types. This fixes a bug in Go programgen where optional outputs are not returned as pointers.
  [#11635](https://github.com/pulumi/pulumi/pull/11635)

- [sdkgen/{dotnet,go,nodejs,python}] Do not generate Result types for functions with empty outputs
  [#11596](https://github.com/pulumi/pulumi/pull/11596)

- [sdk/python] Fix a deadlock on provider-side error with automation api
  [#11595](https://github.com/pulumi/pulumi/pull/11595)

- [sdkgen/{dotnet,nodejs}] Fix imports when a component is using another component from the same schema as a property
  [#11606](https://github.com/pulumi/pulumi/pull/11606)
  [#11467](https://github.com/pulumi/pulumi/pull/11467)

- [sdkgen/go] Illegal cast in resource constructors when secret-wrapping input arguments.
  [#11673](https://github.com/pulumi/pulumi/pull/11673)


### Miscellaneous

- [sdk/nodejs] Remove function serialization code for out of suppport NodeJS versions.
  [#11551](https://github.com/pulumi/pulumi/pull/11551)
  queue-merge: true
  run-dispatch-commands: true
  version-set: {
  "dotnet": "6.0.x",
  "go": "1.18.x",
  "nodejs": "14.x",
  "python": "3.9.x"
}

## 3.49.0 (2022-12-08)


### Features

- [sdk] Add methods to cast pointer types to corresponding Pulumi Ptr types
  [#11539](https://github.com/pulumi/pulumi/pull/11539)

- [yaml] [Updates Pulumi YAML to v1.0.4](https://github.com/pulumi/pulumi-yaml/releases/tag/v1.0.4) unblocking Docker Image resource support in a future Docker provider release.
  [#11583](https://github.com/pulumi/pulumi/pull/11583)

- [backend/service] Allows the service to opt into a bandwidth-optimized DIFF protocol for storing checkpoints. Previously this required setting the PULUMI_OPTIMIZED_CHECKPOINT_PATCH env variable on the client. This env variable is now deprecated.
  [#11421](https://github.com/pulumi/pulumi/pull/11421)

- [cli/about] Add fully qualified stack name to current stack.
  [#11387](https://github.com/pulumi/pulumi/pull/11387)

- [sdk/{dotnet,nodejs}] Add InvokeSingle variants to dotnet and nodejs SDKs
  [#11564](https://github.com/pulumi/pulumi/pull/11564)


### Bug Fixes

- [docs] Exclude id output property for component resources
  [#11469](https://github.com/pulumi/pulumi/pull/11469)

- [engine] Fix an assert for resources being replaced but also pending deletion.
  [#11475](https://github.com/pulumi/pulumi/pull/11475)

- [pkg] Fixes codegen/python generation of non-string secrets in provider properties
  [#11494](https://github.com/pulumi/pulumi/pull/11494)

- [pkg/testing] Optionally caches python venvs for testing
  [#11532](https://github.com/pulumi/pulumi/pull/11532)

- [programgen] Improve error message for invalid enum values on `pulumi convert`.
  [#11019](https://github.com/pulumi/pulumi/pull/11019)

- [programgen] Interpret schema.Asset as pcl.AssetOrArchive.
  [#11593](https://github.com/pulumi/pulumi/pull/11593)

- [programgen/go] Convert the result of immediate invokes to ouputs when necessary.
  [#11480](https://github.com/pulumi/pulumi/pull/11480)

- [programgen/nodejs] Add `.` between `?` and `[`.
  [#11477](https://github.com/pulumi/pulumi/pull/11477)

- [programgen/nodejs] Fix capitalization when generating `fs.readdirSync`.
  [#11478](https://github.com/pulumi/pulumi/pull/11478)

- [sdk/nodejs] Fix regression when passing a provider to a MLC
  [#11509](https://github.com/pulumi/pulumi/pull/11509)

- [sdk/python] Allows for duplicate output values in python
  [#11559](https://github.com/pulumi/pulumi/pull/11559)

- [sdkgen/go] Fixes superfluous newline being added between documentation comment and package statement in doc.go
  [#11492](https://github.com/pulumi/pulumi/pull/11492)

- [sdkgen/nodejs] Generate JS doc comments for output-versioned invokes and use explicit any type.
  [#11511](https://github.com/pulumi/pulumi/pull/11511)

## 3.48.0 (2022-11-23)


### Bug Fixes

- [cli] Don't print update plan message with --json.
  [#11454](https://github.com/pulumi/pulumi/pull/11454)

- [cli] `up --yes` should not use update plans.
  [#11445](https://github.com/pulumi/pulumi/pull/11445)

## 3.47.2 (2022-11-22)


### Features

- [cli] Add prompt to `up` to use experimental update plans.
  [#11353](https://github.com/pulumi/pulumi/pull/11353)


### Bug Fixes

- [sdk/python] Don't error on type mismatches when using input values for outputs
  [#11422](https://github.com/pulumi/pulumi/pull/11422)

## 3.47.1 (2022-11-18)


### Bug Fixes

- [sdk/{dotnet,go,nodejs}] Attempt to select stack then create as fallback on 'createOrSelect'
  [#11402](https://github.com/pulumi/pulumi/pull/11402)

## 3.47.0 (2022-11-17)


### Features

- [cli] Added "--from=tf" to pulumi convert.
  [#11341](https://github.com/pulumi/pulumi/pull/11341)

- [engine] Engine and Golang support for language plugins starting providers directly.
  [#10916](https://github.com/pulumi/pulumi/pull/10916)

- [sdk/dotnet] Add DictionaryInvokeArgs for dynamically constructing invoke input bag of properties.
  [#11335](https://github.com/pulumi/pulumi/pull/11335)

- [sdk/go] Allow sane conversions for `As*Map*` and `As*Array*` conversions.
  [#11351](https://github.com/pulumi/pulumi/pull/11351)

- [sdkgen/{dotnet,nodejs}] Add default dependencies for generated SDKs.
  [#11315](https://github.com/pulumi/pulumi/pull/11315)

- [sdkgen/nodejs] Splits input and output definitions into multiple files.
  [#10831](https://github.com/pulumi/pulumi/pull/10831)


### Bug Fixes

- [cli] Fix stack selection prompt.
  [#11354](https://github.com/pulumi/pulumi/pull/11354)

- [engine] Always keep resources when pulumi:pulumi:getResource is invoked
  [#11382](https://github.com/pulumi/pulumi/pull/11382)

- [pkg] Fix a panic in codegen for an edge case involving object expressions without corresponding function arguments.
  [#11311](https://github.com/pulumi/pulumi/pull/11311)

- [programgen] Enable type checking for resource attributes
  [#11371](https://github.com/pulumi/pulumi/pull/11371)

- [cli/display] Fix text cutting off prior to the edge of the terminal
  [#11202](https://github.com/pulumi/pulumi/pull/11202)

- [programgen/{dotnet,go,nodejs,python}] Don't generate traverse errors when typechecking a dynamic type
  [#11359](https://github.com/pulumi/pulumi/pull/11359)

- [sdk/{go,nodejs,python}] Set acceptResources when invoking pulumi:pulumi:getResource
  [#11382](https://github.com/pulumi/pulumi/pull/11382)

- [sdk/python] Copy ResourceOptions correctly during a merge.
  [#11327](https://github.com/pulumi/pulumi/pull/11327)

## 3.46.1 (2022-11-09)


### Features

- [cli] Enables debug tracing of Pulumi gRPC internals: `PULUMI_DEBUG_GRPC=$PWD/grpc.json pulumi up`
  [#11085](https://github.com/pulumi/pulumi/pull/11085)

- [cli/display] Improve the usability of the interactive dipslay by making the treetable scrollable
  [#11200](https://github.com/pulumi/pulumi/pull/11200)

- [pkg] Add `DeletedWith` as a resource option.
  [#11095](https://github.com/pulumi/pulumi/pull/11095)

- [programgen] More programs can be converted to Pulumi when using `pulumi convert`, provider bridging, and conversion tools by allowing property accesses and field names to fall back to a case insensitive lookup.
  [#11266](https://github.com/pulumi/pulumi/pull/11266)


### Bug Fixes

- [engine] Disable auto parenting to see if that fixes #10950.
  [#11272](https://github.com/pulumi/pulumi/pull/11272)

- [yaml] [Updates Pulumi YAML to v1.0.2](https://github.com/pulumi/pulumi-yaml/releases/tag/v1.0.2) which fixes a bug encountered using templates with project level config.
  [#11296](https://github.com/pulumi/pulumi/pull/11296)

- [sdkgen/go] Allow resource names that conflict with additional types.
  [#11244](https://github.com/pulumi/pulumi/pull/11244)

- [sdkgen/go] Guard against conflicting field names.
  [#11262](https://github.com/pulumi/pulumi/pull/11262)

- [sdk/python] Handle None being passed to register_resource_outputs.
  [#11226](https://github.com/pulumi/pulumi/pull/11226)

## 3.46.0 (2022-11-02)


### Features

- [programgen/{dotnet,go,java,nodejs,python}] Support a logical name for config vars
  [#11231](https://github.com/pulumi/pulumi/pull/11231)

- [sdk/dotnet] Make the `LocalSerializer` class public.
  [#11106](https://github.com/pulumi/pulumi/pull/11106)

- [sdk/yaml] [Updates Pulumi YAML to v1.0.0](https://github.com/pulumi/pulumi-yaml/releases/tag/v1.0.0) containing runtime support for external config.
  [#11222](https://github.com/pulumi/pulumi/pull/11222)


### Bug Fixes

- [engine] Fix a bug in update plans handling resources being replaced due to other resources being deleted before replacement.
  [#11009](https://github.com/pulumi/pulumi/pull/11009)

- [engine] Pending deletes are no longer executed before everything else. This correctly handles dependencies for resource graphs that were partially deleted.
  [#11027](https://github.com/pulumi/pulumi/pull/11027)

- [engine] Expand duplicate URN checks across direct URNs and aliases.
  [#11212](https://github.com/pulumi/pulumi/pull/11212)

## 3.45.0 (2022-10-31)


### Features

- [auto/dotnet] Support for remote operations
  [#11194](https://github.com/pulumi/pulumi/pull/11194)

- [cli/config] Typing made optional, extended short-hand values to arrays and correctly pass stack name to config validator
  [#11192](https://github.com/pulumi/pulumi/pull/11192)

- [auto/go] Support for remote operations
  [#11168](https://github.com/pulumi/pulumi/pull/11168)

- [auto/nodejs] Support for remote operations
  [#11170](https://github.com/pulumi/pulumi/pull/11170)

- [auto/python] Support for remote operations
  [#11174](https://github.com/pulumi/pulumi/pull/11174)


### Bug Fixes

- [sdk/{go,yaml}] Block IsSecret until secretness is known
  [#11189](https://github.com/pulumi/pulumi/pull/11189)

- [sdk/{go,yaml}] Prevent race on resource output
  [#11186](https://github.com/pulumi/pulumi/pull/11186)

## 3.44.3 (2022-10-28)


### Features

- [cli/state] Add the --target-dependents flag to `pulumi state delete`
  [#11164](https://github.com/pulumi/pulumi/pull/11164)


### Bug Fixes

- [cli] Hard reset the templates checkout to work around a go-git issue with ignored files.
  [#11175](https://github.com/pulumi/pulumi/pull/11175)

- [auto/dotnet] allow deserializing complex stack config values.
  [#11143](https://github.com/pulumi/pulumi/pull/11143)

- [auto/{dotnet,go,nodejs,python}] detect concurrent update error from local backend.
  [#11146](https://github.com/pulumi/pulumi/pull/11146)

## 3.44.2 (2022-10-26)


### Features

- [cli] Allow globbing for resources that do not yet exist
  [#11150](https://github.com/pulumi/pulumi/pull/11150)

- [auto/dotnet] Add Json option to UpdateOptions.
  [#11148](https://github.com/pulumi/pulumi/pull/11148)


### Bug Fixes

- [build] Fix release build to continue to use MacOS 11.
  [#11155](https://github.com/pulumi/pulumi/pull/11155)

- [engine] Prevent concurrent read/writes to the component providers map.
  [#11151](https://github.com/pulumi/pulumi/pull/11151)

## 3.44.1 (2022-10-25)


### Bug Fixes

- [engine] Fix an invalid cast in analyzer plugins.
  [#11141](https://github.com/pulumi/pulumi/pull/11141)

## 3.44.0 (2022-10-24)


### Features

- [auto/go] Add InstallPluginFromServer method
  [#10955](https://github.com/pulumi/pulumi/pull/10955)

- [auto/nodejs] Add InstallPluginFromServer
  [#10955](https://github.com/pulumi/pulumi/pull/10955)

- [auto/python] Add install_plugin_from_server
  [#10955](https://github.com/pulumi/pulumi/pull/10955)

- [cli] Implement initial MVP for hierarchical and structured project configuration.
  [#10832](https://github.com/pulumi/pulumi/pull/10832)

- [cli] Allow rotating the passphrase non-interactively
  [#11094](https://github.com/pulumi/pulumi/pull/11094)

- [programgen] Add error reporting infrastructure
  [#11032](https://github.com/pulumi/pulumi/pull/11032)


### Bug Fixes

- [ci] Fix pull request URLs in Pulumi changelogs
  [#11060](https://github.com/pulumi/pulumi/pull/11060)

- [engine] Fix type validation of stack config with secure values.
  [#11084](https://github.com/pulumi/pulumi/pull/11084)

- [cli/engine] Component Resources inherit thier parents providers map
  [#10933](https://github.com/pulumi/pulumi/pull/10933)

- [cli/import] Only trigger an import when necessary during refresh.
  [#11100](https://github.com/pulumi/pulumi/pull/11100)

- [sdk/go] Allow decoding *asset and *archive values
  [#11053](https://github.com/pulumi/pulumi/pull/11053)

- [sdkgen/{go,python}] Handle hypheneated names in go and python
  [#11049](https://github.com/pulumi/pulumi/pull/11049)

- [sdk/nodejs] Fixes loss of undefined type case in `all()`
  [#11048](https://github.com/pulumi/pulumi/pull/11048)

- [sdk/python] pulumi.automation.create_or_select_stack() attempts to select the stack before attempting to create
  [#11115](https://github.com/pulumi/pulumi/pull/11115)

- [sdk/python] Python runtime now respects the --parallel flag.
  [#11122](https://github.com/pulumi/pulumi/pull/11122)


### Miscellaneous

- [protobuf] Bumps python grpcio version
  [#11067](https://github.com/pulumi/pulumi/pull/11067)

- [sdk/go] Update notes, update the deprecated functions, make some lint.
  [#11002](https://github.com/pulumi/pulumi/pull/11002)

## 3.43.1 (2022-10-15)


### Bug Fixes

- [sdkgen/{go,python}] Revert 10738, fixing python class generation
  [#11033](https://github.com/pulumi/pulumi/pull/11033)

## 3.43.0 (2022-10-14)


### Features

- [auto/nodejs] Adds support for parallel programs in NodeJS Automation API
  [#10568](https://github.com/pulumi/pulumi/pull/10568)

- [backend/service] Implements diff-based snapshot saving protocol that reduces bandwidth on large stacks. To opt into this feature, set the environment variable and value `PULUMI_OPTIMIZED_CHECKPOINT_PATCH=true`.
  [#10788](https://github.com/pulumi/pulumi/pull/10788)

- [engine] Adds structured alias support to the engine
  [#10819](https://github.com/pulumi/pulumi/pull/10819)

- [cli/display] Displays time elapsed when modifying a resource.
  [#10953](https://github.com/pulumi/pulumi/pull/10953)

- [sdk/go] Modifies built-in As-ArrayOutput methods to attempt to convert []interface{} to []T.
  [#10991](https://github.com/pulumi/pulumi/pull/10991)

- [sdkgen/go] Add `modulePath` to go, allowing accurate `go.mod` files for prerelease packages
  [#10944](https://github.com/pulumi/pulumi/pull/10944)

- [cli/new] Add --remove flag to`pulumi destroy`
  [#10943](https://github.com/pulumi/pulumi/pull/10943)


### Bug Fixes

- [cli] Project path is included in error messages when a project can't be loaded.
  [#10973](https://github.com/pulumi/pulumi/pull/10973)

- [cli/display] Fix gocloud unconditonally writing to stderr.
  [#11007](https://github.com/pulumi/pulumi/pull/11007)

- [cli/{display,engine}] Use of unsupported ResourceOptions on components will no longer raise resource warnings, instead they are just logged to the diagnostic error stream.
  [#11010](https://github.com/pulumi/pulumi/pull/11010)

- [cli/import] Handle importing resource properties that are typed as a union
  [#10995](https://github.com/pulumi/pulumi/pull/10995)

- [cli/package] Require a path separator for path based binaries. This allows us to distinguish between ./myProvider (execute the binary at path) and myProvider (execute the installed plugin).
  [#11015](https://github.com/pulumi/pulumi/pull/11015)

- [programgen/dotnet] Annotate deeply nested objects with their schema types and apply property name overrides
  [#10976](https://github.com/pulumi/pulumi/pull/10976)

- [programgen/go] Fixes int constant range expressions for go
  [#10979](https://github.com/pulumi/pulumi/pull/10979)

- [programgen/go] Missing default case handling when generating local variables
  [#10978](https://github.com/pulumi/pulumi/pull/10978)

- [sdk/go] Avoid backfilling property deps for Go
  [#11021](https://github.com/pulumi/pulumi/pull/11021)

- [sdkgen] Re-enables caching the schemas of versioned provider plugins.
  [#10971](https://github.com/pulumi/pulumi/pull/10971)

- [programgen/python] Recursively annotate expressions under invoke calls with their associated schema types
  [#10958](https://github.com/pulumi/pulumi/pull/10958)


### Miscellaneous

- [yaml] "[Updates Pulumi YAML to v0.5.10](https://github.com/pulumi/pulumi-yaml/releases/tag/v0.5.10) containing bug fixes and improvements primarily for `pulumi convert` from YAML."
  [#11018](https://github.com/pulumi/pulumi/pull/11018)

## 3.42.0 (2022-10-07)


### Bug Fixes

- [cli/new] Fix cloning templates from Azure DevOps repos.
  [#10954](https://github.com/pulumi/pulumi/pull/10954)

- [docs] Allow more flexible parsing when extracting examples from doc comments
  [#10913](https://github.com/pulumi/pulumi/pull/10913)

- [sdkgen/python] Fixes dangling type-refs generated under compatibility=tfbridge20 for schemas that refer to types aross modules.
  [#10935](https://github.com/pulumi/pulumi/pull/10935)

## 3.41.1 (2022-10-05)


### Features

- [backend] Allows CLI auth for Azure blob storage
  [#10900](https://github.com/pulumi/pulumi/pull/10900)

- [cli/{about,plugin}] Remove experimental feature for plugins from private github releases. This is now supported by `github:` plugin urls, see https://www.pulumi.com/docs/guides/pulumi-packages/how-to-author/#support-for-github-releases.
  [#10896](https://github.com/pulumi/pulumi/pull/10896)

- [sdk/go] Adds an `UnsafeAwaitOutput` function to the Go SDK. This permits a workaround for component providers and other advanced scenarios where resources created are conditional on an output.
  [#10877](https://github.com/pulumi/pulumi/pull/10877)

- [sdk/python] Add invoke to Provider interface.
  [#10906](https://github.com/pulumi/pulumi/pull/10906)

- [sdk/python] Add Output.format to the python SDK.
  [#10919](https://github.com/pulumi/pulumi/pull/10919)

- [yaml] [Updates Pulumi YAML to v0.5.9](https://github.com/pulumi/pulumi-yaml/releases/tag/v0.5.9)
  [#10937](https://github.com/pulumi/pulumi/pull/10937)


### Bug Fixes

- [cli] Prevent sending on a closed channel panics during 'pulumi convert'
  [#10893](https://github.com/pulumi/pulumi/pull/10893)

- [programgen/go] Fix codegen for `__apply` functions
  [#10775](https://github.com/pulumi/pulumi/pull/10775)

- [sdk/go] Go programs run with Go 1.17 or below failed due to go mod tidy being run with -compat=1.18. The change is reverted.
  [#10865](https://github.com/pulumi/pulumi/pull/10865)

- [sdk/go] Fixed bug in (ours, theirs) to (theirs, theirs)
  [#10881](https://github.com/pulumi/pulumi/pull/10881)

- [sdk/python] Fix KeyError in UpdateSummary.
  [#10907](https://github.com/pulumi/pulumi/pull/10907)

- [sdkgen/nodejs] Fixes a bug with lazy-loaded modules that caused mixins to observe unexpected null values.
  [#10871](https://github.com/pulumi/pulumi/pull/10871)

## 3.40.2 (2022-09-27)


### Features

- [cli] Allow per-execution override of the cloud secrets provider url via the `PULUMI_CLOUD_SECRET_OVERRIDE` environment variable. This allows a temporary replacement without updating the stack config, such a during CI. This does not effect stacks using service secrets or passphrases.
  [#10749](https://github.com/pulumi/pulumi/pull/10749)
  [#10749](https://github.com/pulumi/pulumi/pull/10749)
  [#10749](https://github.com/pulumi/pulumi/pull/10749)

- [cli/new] Enables `pulumi new` to use templates from Azure DevOps(currently limited to master/main branches and does not support providing subdirectories).
  [#10789](https://github.com/pulumi/pulumi/pull/10789)

- [engine] 'pulumi policy new' now uses the same system as 'pulumi new' to install dependencies.
  [#10797](https://github.com/pulumi/pulumi/pull/10797)

- [programgen] Support resource option "version" in `pulumi convert` to select specific provider SDK versions.
  [#10194](https://github.com/pulumi/pulumi/pull/10194)

- [yaml] [Updates Pulumi YAML to v0.5.8](https://github.com/pulumi/pulumi-yaml/releases/tag/v0.5.8)
  [#10856](https://github.com/pulumi/pulumi/pull/10856)

- [cli/plugin] Don't retry plugin downloads in 403 and 404 responses
  [#10803](https://github.com/pulumi/pulumi/pull/10803)

- [sdk/dotnet] Added `Deployment.OrganizationName` to return the current organization if available.
  [#10564](https://github.com/pulumi/pulumi/pull/10564)

- [sdk/go] Pulumi Go Programs now support a Pulumi.yaml option `buildTarget: path/to/binary` to compile/recompile a Go binary to that location.
  [#10731](https://github.com/pulumi/pulumi/pull/10731)

- [sdk/go] Added `Context.Organization` to return the current organization if available.
  [#10811](https://github.com/pulumi/pulumi/pull/10811)


### Bug Fixes

- [ci] Re-enable Homebrew Tap publishing.
  [#10796](https://github.com/pulumi/pulumi/pull/10796)

- [cli] Fixes --tracing to account for response parsing in HTTP api/* spans.
  [#10828](https://github.com/pulumi/pulumi/pull/10828)

- [cli] Fixes Pulumi.yaml validation error when the `refresh: always` option is specified
  [#10833](https://github.com/pulumi/pulumi/pull/10833)

- [engine] Mark pulumi-analyzer-policy and pulumi-analyzer-policy-python as bundled plugins.
  [#10817](https://github.com/pulumi/pulumi/pull/10817)

- [engine] Fix node and python MLCs on Windows.
  [#10827](https://github.com/pulumi/pulumi/pull/10827)

- [sdkgen/dotnet] Fixes a .NET SDK codegen bug when emitting functions with secret parameters.
  [#10840](https://github.com/pulumi/pulumi/pull/10840)

- [sdkgen/dotnet] Fix the type emitted for `ImmutableArray.Create` and `ImmutableDictionary.Create` for secret properties.
  [#10850](https://github.com/pulumi/pulumi/pull/10850)

- [sdk/nodejs] The `@pulumi/pulumi` package is now interoperable with ESModules.
  [#10622](https://github.com/pulumi/pulumi/pull/10622)

- [sdk/{nodejs,python}] `getOrganization` now returns "organization" by default.
  [#10820](https://github.com/pulumi/pulumi/pull/10820)

- [programgen/yaml] Fix incorrect import for non-pulumi owned package on convert
  [#10727](https://github.com/pulumi/pulumi/pull/10727)

## 3.40.1 (2022-09-17)


### Features

- [backend] Adds a flag `PULUMI_SKIP_CHECKPOINTS=true` that makes Pulumi skip saving state checkpoints as it modifies resources and only save the final state of a deployment. 
  [#10750](https://github.com/pulumi/pulumi/pull/10750)

   This is an experimental feature that also requires `PULUMI_EXPERIMENTAL=true` to be set.

   Using the feature introduces risk that in the case of network disconnect or crash state edits will be lost and may require manual recovery. When this risk is acceptable, using the feature can speed up Pulumi deployments.

   See also:

     - [Checkpoints](https://www.pulumi.com/docs/intro/concepts/state/#checkpoints)
     - [#10668](https://github.com/pulumi/pulumi/issues/10668)

- [ci] Improves first-time contributor developer experience and reduces test execution time by defaulting `integration.ProgramTest` to a filestate backend. Tests that require running against a service should set `RequireService` to `true`.
  [#10720](https://github.com/pulumi/pulumi/pull/10720)

- [cli] Add a package author focused subcommand: `pulumi package` with subcommands `pulumi package gen-sdk` and `pulumi package get-schema`.
  [#10711](https://github.com/pulumi/pulumi/pull/10711)

- [cli] Use "https://github.com/pulumi/pulumi/blob/master/sdk/go/common/workspace/project.json" to validate loaded project files.
  [#10596](https://github.com/pulumi/pulumi/pull/10596)


### Bug Fixes

- [sdk/go] Correctly handle nil resource references in the RPC layer.
  [#10739](https://github.com/pulumi/pulumi/pull/10739)

## 3.40.0 (2022-09-14)

### Bug Fixes

- [engine] Plugin resolution now automatically installs any missing plugins as they are encountered.
   [#10691](https://github.com/pulumi/pulumi/pull/10691)

### Miscellaneous

- [ci] Miscellaneous improvements to release process.

## 3.39.4 (2022-09-14)


### Improvements

- [provider/go]: Added support for token authentication in the go providers which use git.
  [#10628](https://github.com/pulumi/pulumi/pull/10628)

- [codegen/go] Chunk the `pulumiTypes.go` file to reduce max file size.
  [#10666](https://github.com/pulumi/pulumi/pull/10666)

### Bug Fixes

- Fix invalid resource type on `pulumi convert` to Go
  [#10670](https://github.com/pulumi/pulumi/pull/10670)

- [auto/nodejs] `onOutput` is now called incrementally as the
  underyling Pulumi process produces data, instead of being called
  once at the end of the process execution. This restores behavior
  that regressed since 3.39.0.
  [#10678](https://github.com/pulumi/pulumi/pull/10678)

### Miscellaneous

- [ci] Migrate to merge queues for more reliable builds
  [#10644](https://github.com/pulumi/pulumi/pull/10644)

## 3.39.3 (2022-09-07)

### Improvements

- [sdk/python] Improve error message when pulumi-python cannot find a main program.
  [#10617](https://github.com/pulumi/pulumi/pull/10617)

- [cli] provide info message to user if a pulumi program contains no resources
  [#10461](https://github.com/pulumi/pulumi/issues/10461)

### Bug Fixes

- [engine/plugins]: Revert change causing third party provider packages to prevent deployment commands (`up`, `preview`, ...)
  when used with the nodejs runtime. Reverts #10530.
  [#10650](https://github.com/pulumi/pulumi/pull/10650)

## 3.39.2 (2022-09-07)

### Improvements

- [sdk/go] Pulumi Go programs, on failure, now log a single error message.
  [#10347](https://github.com/pulumi/pulumi/pull/10347)

- [sdk/nodejs] Updated the vendored version of TypeScript in the NodeJS SDK and runtime from v3.7.3 to v3.8.3
  [#10618](https://github.com/pulumi/pulumi/pull/10618)

### Bug Fixes

- [sdk/nodejs] Calls onOutput in runPulumiCmd
  [#10631](https://github.com/pulumi/pulumi/pull/10631)

## 3.39.1 (2022-09-02)

### Improvements

- [cli] Display outputs last in diff view.
  [#10535](https://github.com/pulumi/pulumi/pull/10535)

- [sdk/python] Dropped support for Python 3.6.
  [#10529](https://github.com/pulumi/pulumi/pull/10529)

- [codegen/nodejs] Support lazy-loading Node modules.
  [#10538](https://github.com/pulumi/pulumi/pull/10538)

- [cli/backend] Gzip compress HTTPS payloads for `pulumi import` and secret decryption against
  the Pulumi Service backend.
  [#10558](https://github.com/pulumi/pulumi/pull/10558)

### Bug Fixes

- [cli] Fix the "no Pulumi.yaml project file found" error message.
  [#10592](https://github.com/pulumi/pulumi/pull/10592)

- [cli/refresh] Do not panic when snapshot is `nil`.
  [#10593](https://github.com/pulumi/pulumi/pull/10593)

- [sdk/{python,nodejs}] Fix the use of `getOrganization` in policy packs.
  [#10574](https://github.com/pulumi/pulumi/pull/10574)

## 3.39.0 (2022-09-01)

### Improvements

- [yaml] [Updates Pulumi YAML to v0.5.5](https://github.com/pulumi/pulumi-yaml/releases/tag/v0.5.5)

- [cli] Allow `pulumi refresh` to interactively resolve pending creates.
  [#10394](https://github.com/pulumi/pulumi/pull/10394)

- [cli] Clarify highlighting of confirmation text in `confirmPrompt`.
  [#10413](https://github.com/pulumi/pulumi/pull/10413)

- [provider/python]: Improved exception display. The traceback is now shorter and it always starts with user code.
  [#10336](https://github.com/pulumi/pulumi/pull/10336)

- [sdk/python] Update PyYAML to 6.0

- [cli/watch] `pulumi watch` now uses relies on a program built on [`watchexec`](https://github.com/watchexec/watchexec)
  to implement recursive file watching, improving performance and cross-platform compatibility.
  This `pulumi-watch` program is now included in releases.
  [#10213](https://github.com/pulumi/pulumi/issues/10213)

- [codegen] Reduce time to execute `pulumi convert` and some YAML programs, depending on providers used, by up to 3 seconds.
  [#10444](https://github.com/pulumi/pulumi/pull/10444)


- [dotnet/sdk] Implement `Deployment.TestAsync` overloads which accept functions that create resources without requiring a stack definition.
  [#10458](https://github.com/pulumi/pulumi/pull/10458)

- [sdk/nodejs] Added stack truncation to `SyntaxError` in nodejs.
  [#10465](https://github.com/pulumi/pulumi/pull/10465)

- [sdk/python] Makes global SETTINGS values context-aware to not leak state between Pulumi programs running in parallel
  [#10402](https://github.com/pulumi/pulumi/pull/10402)

- [sdk/python] Makes global ROOT, CONFIG, _SECRET_KEYS ContextVars to not leak state between parallel inline Pulumi programs
  [#10472](https://github.com/pulumi/pulumi/pull/10472)

- [sdk/go] Improve error messages for `StackReference`s
  [#10477](https://github.com/pulumi/pulumi/pull/10477)

- [sdk/dotnet] Added `Output.CreateSecret<T>(Output<T> value)` to set the secret bit on an output value.
  [#10467](https://github.com/pulumi/pulumi/pull/10467)

- [policy] `pulumi policy publish` now takes into account `.gitignore` files higher in the file tree.
  [#10493](https://github.com/pulumi/pulumi/pull/10493)

- [sdk/go] enable direct compilation via `go build`(set `PULUMI_GO_USE_RUN=true` to opt out)
  [#10375](https://github.com/pulumi/pulumi/pull/10375)

- [cli/backend] Updates no longer immediately renew the token but wait
  until the token is halfway through its expiration period. Currently
  it is assumed tokens expire in 5 minutes, so with this change the
  first lease renewal now happens approximately 2.5 minutes after the
  start of the update. The change optimizes startup latency for Pulumi
  CLI. [#10462](https://github.com/pulumi/pulumi/pull/10462)

- [cli/plugin] `plugin install` now supports a `--checksum` option.
  [#10528](https://github.com/pulumi/pulumi/pull/10528)

- [sdk/{nodejs/python}] Added `getOrganization()` to return the current organization if available.
  [#10504](https://github.com/pulumi/pulumi/pull/10504)

### Bug Fixes

- [codegen/go] Fix StackReference codegen.
  [#10260](https://github.com/pulumi/pulumi/pull/10260

- [engine/backends]: Fix bug where File state backend failed to apply validation to stack names, resulting in a panic.
  [#10417](https://github.com/pulumi/pulumi/pull/10417)

- [cli] Fix VCS detection for domains other than .com and .org.
  [#10415](https://github.com/pulumi/pulumi/pull/10415)

- [codegen/go] Fix incorrect method call for reading floating point values from configuration.
  [#10445](https://github.com/pulumi/pulumi/pull/10445)

- [engine]: HTML characters are no longer escaped in JSON output.
  [#10440](https://github.com/pulumi/pulumi/pull/10440)

- [codegen/go] Ensure consistency between go docs information and package name
  [#10452](https://github.com/pulumi/pulumi/pull/10452)

- [auto/go] Clone non-default branches (and tags).
  [#10285](https://github.com/pulumi/pulumi/pull/10285)

- [cli] Fixes `survey.v1` panics in Terminal UI introduced in
  [#10130](https://github.com/pulumi/pulumi/issues/10130) in v3.38.0.
  [#10475](https://github.com/pulumi/pulumi/pull/10475)

- [codegen/ts] Fix non-pulumi owned provider import alias.
  [#10447](https://github.com/pulumi/pulumi/pull/10447)

- [codegen/go] Fix import path for non-pulumi owner providers
  [#10485](https://github.com/pulumi/pulumi/pull/10485)

- [cli] Fixes panics on repeat Ctrl+C invocation during long-running updates
  [#10489](https://github.com/pulumi/pulumi/pull/10489)

- [cli] Improve Windows reliability with dependency update to ssh-agent
  [#10486](https://github.com/pulumi/pulumi/pull/10486)

- [sdk/{dotnet,nodejs,python}] Dynamic providers and automation API will not trigger a firewall
  permission prompt, will only accept network requests via loopback address.
  [#10498](https://github.com/pulumi/pulumi/pull/10498)
  [#10502](https://github.com/pulumi/pulumi/pull/10502)
  [#10503](https://github.com/pulumi/pulumi/pull/10503)

- [cli] Fix `pulumi console` command to follow documented behavior in help message/docs.
  [#10509](https://github.com/pulumi/pulumi/pull/10509)

- [sdk/nodejs] Fixes an issue which would occur when multiple processes were spawned and some would receive no stdout/stderr
  [10522](https://github.com/pulumi/pulumi/pull/10522)

- [engine] Plugin resolution now automatically installs any missing plugins as they are encountered.
  [#10530](https://github.com/pulumi/pulumi/pull/10530)

- [python] put python version check after installing dependencies to resolve `fork/exec` warning
  [#10524](https://github.com/pulumi/pulumi/pull/10524)

- [go/codegen] Fix generating invalid Go code when derivatives of input types collide with existing resource types
  [#10551](https://github.com/pulumi/pulumi/pull/10551)

## 3.38.0 (2022-08-16)

### Improvements

- [cli] Updated to the latest version of go-git.
  [#10330](https://github.com/pulumi/pulumi/pull/10330)

- [sdk] Merge python error message and traceback into single error message.
   [#10348](https://github.com/pulumi/pulumi/pull/10348)

- [sdk/python] Support optional default parameters in pulumi.Config
  [#10344](https://github.com/pulumi/pulumi/pull/10344)

- [sdk/nodejs] Adds warning message when entrypoint resolution is ambiguous
  [#3582](https://github.com/pulumi/pulumi/issues/3582)

- [automation] Add options for Automation API in each SDK to control logging and tracing, allowing
  automation API to run with the equivalent of CLI arguments `--logflow`, `--verbose`,
  `--logtostderr`, `--tracing` and `--debug`
  [#10338](https://github.com/pulumi/pulumi/pull/10338)

- [yaml] [Updates Pulumi YAML to v0.5.4](https://github.com/pulumi/pulumi-yaml/releases/tag/v0.5.4)

- [java] [Updates Pulumi Java to v0.5.4](https://github.com/pulumi/pulumi-java/releases/tag/v0.5.4)

- [cli] `pulumi about` now queries language plugins for information, rather than having hardcoded language logic.
  [#10392](https://github.com/pulumi/pulumi/pull/10392)

- [sdk/python] Deprecate PULUMI_TEST_MODE
  [#10400](https://github.com/pulumi/pulumi/pull/10400)


### Bug Fixes

- [cli] Paginate template options
  [#10130](https://github.com/pulumi/pulumi/issues/10130)

- [sdk/dotnet] Fix serialization of non-generic list types.
  [#10277](https://github.com/pulumi/pulumi/pull/10277)

- [codegen/nodejs] Correctly reference external enums.
  [#10286](https://github.com/pulumi/pulumi/pull/10286)

- [sdk/python] Support deeply nested protobuf objects.
  [#10284](https://github.com/pulumi/pulumi/pull/10284)

- Revert [Remove api/renewLease from startup crit path](pulumi/pulumi#10168) to fix #10293.
  [#10294](https://github.com/pulumi/pulumi/pull/10294)

- [codegen/go] Remove superfluous double forward slash from doc.go
  [#10317](https://github.com/pulumi/pulumi/pull/10317)

- [codegen/go] Add an external package cache option to `GenerateProgramOptions`.
  [#10340](https://github.com/pulumi/pulumi/pull/10340)

- [cli/plugins] Don't retry plugin downloads that failed due to local file errors.
  [#10341](https://github.com/pulumi/pulumi/pull/10341)

- [dotnet] Set environment exit code during `Deployment.RunAsync` in case users don't bubble it the program entry point themselves
  [#10217](https://github.com/pulumi/pulumi/pull/10217)

- [cli/display] Fix a panic in the color logic.
  [#10354](https://github.com/pulumi/pulumi/pull/10354

## 3.37.2 (2022-07-29)

### Bug Fixes

- [sdk/dotnet] Fix serialization of non-generic list types.
  [#10277](https://github.com/pulumi/pulumi/pull/10277)

- [codegen/nodejs] Correctly reference external enums.
  [#10286](https://github.com/pulumi/pulumi/pull/10286)

- [sdk/python] Support deeply nested protobuf objects.
  [#10284](https://github.com/pulumi/pulumi/pull/10284)

- Revert [Remove api/renewLease from startup crit path](pulumi/pulumi#10168) to fix #10293.
  [#10294](https://github.com/pulumi/pulumi/pull/10294)

## 3.37.1 (2022-07-27)

### Improvements

- [cli] Groups `pulumi help` commands by category
  [#10170](https://github.com/pulumi/pulumi/pull/10170)

- [sdk/nodejs] Removed stack trace output for Typescript compilation errors
  [#10259](https://github.com/pulumi/pulumi/pull/10259)

### Bug Fixes

- [cli] Fix installation failures on Windows due to release artifacts shipped omitting a folder, `pulumi/*.exe` instead
  of `pulumi/bin/*.exe`.
  [#10264](https://github.com/pulumi/pulumi/pull/10264)

## 3.37.0 (2022-07-27)

### Breaking

- [engine] Engine now always encrypts secret return values in Invoke.
           May break `Language SDKs<3.0.0`
  [#10239](https://github.com/pulumi/pulumi/pull/10239)

### Improvements

- [auto/go] Adds the ability to capture incremental `stderr`
  via the new option `ErrorProgressStreams`.
  [#10179](https://github.com/pulumi/pulumi/pull/10179)

- [cli/plugins] Warn that using GITHUB_REPOSITORY_OWNER is deprecated.
  [#10142](https://github.com/pulumi/pulumi/pull/10142)

- [dotnet/codegen] code generation for csharp Pulumi programs now targets .NET 6
  [#10143](https://github.com/pulumi/pulumi/pull/10143)

- [cli] Allow `pulumi plugin install <type> <pkg> -f <path>` to target a binary
  file or a folder.
  [#10094](https://github.com/pulumi/pulumi/pull/10094)

- [cli/config] Allow `pulumi config cp --path` between objects.
  [#10147](https://github.com/pulumi/pulumi/pull/10147)

- [codegen/schema] Support stack reference as a resource
  [#10174](https://github.com/pulumi/pulumi/pull/10174)

- [backends] When logging in to a file backend, validate that the bucket is accessible.
  [#10012](https://github.com/pulumi/pulumi/pull/10012)

- [cli] Add flag to specify whether to install dependencies on `pulumi convert`.
  [#10198](https://github.com/pulumi/pulumi/pull/10198)

- [cli] Expose `gen-completion` command when running `pulumi --help`.
  [#10218](https://github.com/pulumi/pulumi/pull/10218)

- [sdk/go] Expose context.Context from pulumi.Context.
  [#10190](https://github.com/pulumi/pulumi/pull/10190)

- [cli/plugins] Add local plugin linkage in `Pulumi.yaml`.
  [#10146](https://github.com/pulumi/pulumi/pull/10146)

- [engine] Remove sequence numbers from the engine and provider interfaces.
  [#10203](https://github.com/pulumi/pulumi/pull/10203)

- [engine] The engine will retry plugin downloads that error.
  [#10248](https://github.com/pulumi/pulumi/pull/10248)

### Bug Fixes

- [cli] Only log github request headers at log level 11.
  [#10140](https://github.com/pulumi/pulumi/pull/10140)

- [sdk/go] `config.Encrypter` and `config.Decrypter` interfaces now
  require explicit `Context`. This is a minor breaking change to the
  SDK. The change fixes parenting of opentracing spans that decorate
  calls to the Pulumi Service crypter.

  [#10037](https://github.com/pulumi/pulumi/pull/10037)

- [codegen/go] Support program generation, `pulumi convert` for programs that create explicit
  provider resources.
  [#10132](https://github.com/pulumi/pulumi/issues/10132)

- [sdk/go] Remove the `AsName` and `AsQName` asserting functions.
  [#10156](https://github.com/pulumi/pulumi/pull/10156)

- [python] PULUMI_PYTHON_CMD is checked for deciding what python binary to use in a virtual environment.
  [#10155](https://github.com/pulumi/pulumi/pull/10155)

- [cli] Reduced the noisiness of `pulumi new --help` by replacing the list of available templates to just the number.
  [#10164](https://github.com/pulumi/pulumi/pull/10164)

- [cli] Revert "Add last status to `pulumi stack ls` output #10059"
  [#10221](https://github.com/pulumi/pulumi/pull/10221)

- [python] Fix overriding of PATH on Windows.
  [#10236](https://github.com/pulumi/pulumi/pull/10236)

- [dotnet/codgen] Allow specified root namespace to be suffixed with "Pulumi" when generating packages
  [#10245](https://github.com/pulumi/pulumi/pull/10245)

- [dotnet/sdk] Serialize immutable arrays initialized by default.
  [#10247](https://github.com/pulumi/pulumi/pull/10247)

- [dotnet/codegen] Override static `Empty` property to return concrete argument types
  [#10250](https://github.com/pulumi/pulumi/pull/10250)

## 3.36.0 (2022-07-13)

### Improvements

- [cli] Display outputs during the very first preview.
  [#10031](https://github.com/pulumi/pulumi/pull/10031)

- [cli] Add Last Status to `pulumi stack ls` output.
  [#6148](https://github.com/pulumi/pulumi/pull/6148)

- [cli] Allow pulumi `destroy -s <stack>` if not in a Pulumi project dir
  [#9918](https://github.com/pulumi/pulumi/pull/9918)

- [protobuf] Pulumi protobuf messages are now namespaced under "pulumi".
  [#10074](https://github.com/pulumi/pulumi/pull/10074)

- [cli] Truncate long stack outputs
  [#9905](https://github.com/pulumi/pulumi/issues/9905)

- [sdk/go] Add `As*Output` methods to `AnyOutput`
  [#10085](https://github.com/pulumi/pulumi/pull/10085)

- [yaml] [Updates Pulumi YAML to v0.5.3](https://github.com/pulumi/pulumi-yaml/releases/tag/v0.5.3)

- [sdk/go] Accept a short branch name in `GitRepo.Branch`
  [#10118](https://github.com/pulumi/pulumi/pull/10118)

### Bug Fixes

- [cli] `pulumi convert` help text is wrong
  [#9892](https://github.com/pulumi/pulumi/issues/9892)

- [go/codegen] fix error assignment when creating a new resource in generated go code
  [#10049](https://github.com/pulumi/pulumi/pull/10049)

- [cli] `pulumi convert` generates incorrect input parameter names for C#
  [#10042](https://github.com/pulumi/pulumi/issues/10042)

- [engine] Un-parent child resource when a resource is deleted during a refresh.
  [#10073](https://github.com/pulumi/pulumi/pull/10073)

- [cli] `pulumi state change-secrets-provider` now takes `--stack` into account
  [#10075](https://github.com/pulumi/pulumi/pull/10075)

- [nodejs/sdkgen] Default set `pulumi.name` in package.json to the pulumi package name.
  [#10088](https://github.com/pulumi/pulumi/pull/10088)

- [sdk/python] update protobuf library to v4 which speeds up pulumi CLI dramatically on M1 machines
  [#10063](https://github.com/pulumi/pulumi/pull/10063)

- [engine] Fix data races discovered in CLI and Go SDK that could cause nondeterministic behavior
  or a panic.
  [#10081](https://github.com/pulumi/pulumi/pull/10081),
  [#10100](https://github.com/pulumi/pulumi/pull/10100)

- [go] Fix panic when returning pulumi.Bool, .String, .Int, and .Float64 in the argument to
  ApplyT and casting the result to the corresponding output, e.g.: BoolOutput.
  [#10103](https://github.com/pulumi/pulumi/pull/10103)

## 3.35.3 (2022-07-01)

### Improvements

- [plugins] Plugin download urls now support GitHub as a first class url schema. For example "github://api.github.com/pulumiverse".
  [#9984](https://github.com/pulumi/pulumi/pull/9984)

- [nodejs] No longer roundtrips requests for the stack URN via the engine.
  [#9680](https://github.com/pulumi/pulumi/pull/9680)

### Bug Fixes

- [cli] `pulumi convert` supports provider packages without a version.
  [#9976](https://github.com/pulumi/pulumi/pull/9976)

- [cli] Revert changes to how --target works. This means that non-targeted resources do need enough valid inputs to pass Check.
  [#10024](https://github.com/pulumi/pulumi/pull/10024)

## 3.35.2 (2022-06-29)

### Improvements

- [sdk/go] Added `PreviewDigest` for third party tools to be able to ingest the preview json
  [#9886](https://github.com/pulumi/pulumi/pull/9886)

- [cli] Do not require the `--yes` option if the `--skip-preview` option is set.
  [#9972](https://github.com/pulumi/pulumi/pull/9972)

- [yaml] [Updates Pulumi YAML to v0.5.2](https://github.com/pulumi/pulumi-yaml/releases/tag/v0.5.2),
  containing bug fixes and improvements primarily for `pulumi convert` from YAML.
  [#9993](https://github.com/pulumi/pulumi/pull/9993)

### Bug Fixes

- [engine] Filter out non-targeted resources much earlier in the engine cycle.
  [#9960](https://github.com/pulumi/pulumi/pull/9960)

- [cli] Fix a panic in `pulumi plugin ls --project --json`.
  [#9998](https://github.com/pulumi/pulumi/pull/9998)

- [engine] Revert support for aliases in the engine.
  [#9999](https://github.com/pulumi/pulumi/pull/9999)

## 3.35.1 (2022-06-23)

### Improvements

- [cli] The engine will now warn when a resource option is applied to a Component resource when that option will have no effect. This extends [#9863](https://github.com/pulumi/pulumi/pull/9863) which only warns for the `ignoreChanges` resource options.
  [#9921](https://github.com/pulumi/pulumi/pull/9921)

- [auto/*] Add a option to control the `--show-secrets` flag in the automation API.
  [#9879](https://github.com/pulumi/pulumi/pull/9879)

### Bug Fixes

- [auto/go] Fix passing of the color option.
  [#9940](https://github.com/pulumi/pulumi/pull/9940)

- [engine] Fix panic from unexpected resource name formats.
  [#9950](https://github.com/pulumi/pulumi/pull/9950)

## 3.35.0 (2022-06-22)

### Improvements

- [auto/*] Add `--policy-pack` and `--policy-pack-configs` options to automation API.
  [#9872](https://github.com/pulumi/pulumi/pull/9872)

- [cli] The engine now produces a warning when the 'ignoreChanges' option is applied to a Component resource.
  [#9863](https://github.com/pulumi/pulumi/pull/9863)

- [sdk/python] Changed `Output[T].__str__()` to return an informative message rather than "<pulumi.output.Output object at 0x012345ABCDEF>".
  [#9848](https://github.com/pulumi/pulumi/pull/9848)

- [cli] The engine will now default resource parent to the root stack if it exists.
  [#9481](https://github.com/pulumi/pulumi/pull/9481)

- [engine] Reduce memory usage in convert and yaml programs by caching of package schemas.
  [#9684](https://github.com/pulumi/pulumi/issues/9684)

- [sdk/go] Added `NewUniqueName` for providers to use for generating autonames.
  [#9852](https://github.com/pulumi/pulumi/pull/9852)

- [engine] The engine now understands alias objects which it can resolve to URNs, requiring less logic in SDKs.
  [#9731](https://github.com/pulumi/pulumi/pull/9731)

- [sdk/dotnet] The dotnet SDK will now send alias objects rather than URNs to the engine.
  [#9731](https://github.com/pulumi/pulumi/pull/9731)

- [cli] Add java to `pulumi convert`
  [#9917](https://github.com/pulumi/pulumi/pull/9917)

### Bug Fixes

- [sdk/go] Handle nils in mapper encoding.
  [#9810](https://github.com/pulumi/pulumi/pull/9810)

- [engine] Explicit providers use the same plugin as default providers unless otherwise requested.
  [#9708](https://github.com/pulumi/pulumi/pull/9708)

- [sdk/go] Correctly parse nested git projects in GitLab.
  [#9354](https://github.com/pulumi/pulumi/issues/9354)

- [sdk/go] Mark StackReference keys that don't exist as unknown. Error when converting unknown keys to strings.
  [#9855](https://github.com/pulumi/pulumi/pull/9855)

- [sdk/go] Precisely mark values obtained via stack reference `Get...Output(key)` methods as secret or not.
  [#9842](https://github.com/pulumi/pulumi/pull/9842)

- [codegen/go] Import external Enum types as external.
  [#9920](https://github.com/pulumi/pulumi/pull/9920)

- [codegen/go] Correctly generate nested `Input` and `Ouput` collection types.
  [#9887](https://github.com/pulumi/pulumi/pull/9887)

- [engine] Revert the additional secret outputs warning until the engine can understand optional outputs.
  [#9922](https://github.com/pulumi/pulumi/pull/9922)

## 3.34.1 (2022-06-10)

### Improvements

- [cli/python] Respond to SIGINT when installing plugins.
  [#9793](https://github.com/pulumi/pulumi/pull/9793)

- [codegen/go] Always chose the correct version when `respectSchemaVersion` is set.
  [#9798](https://github.com/pulumi/pulumi/pull/9798)

### Bug Fixes

- [sdk/python] Better explain the keyword arguments to create(etc)_stack.
  [#9794](https://github.com/pulumi/pulumi/pull/9794)

- [cli] Revert changes causing a panic in `pulumi destroy` that tried to operate without config files.
  [#9821](https://github.com/pulumi/pulumi/pull/9821)

- [cli] Revert to statically linked binaries on Windows and Linux,
  fixing a regression introduced in 3.34.0
  [#9816](https://github.com/pulumi/pulumi/issues/9816)

- [codegen/python] ResourceOptions are no longer mutated by resources.
  [#9802](https://github.com/pulumi/pulumi/pull/9802)

## 3.34.0 (2022-06-08)

### Improvements

- [codegen/go] Handle long and complicated traversals in a nicer way.
  [#9726](https://github.com/pulumi/pulumi/pull/9726)

- [cli] Allow pulumi `destroy -s <stack>` if not in a Pulumi project dir
  [#9613](https://github.com/pulumi/pulumi/pull/9613)

- [cli] Plugins will now shut themselves down if they can't contact the engine that started them.
  [#9735](https://github.com/pulumi/pulumi/pull/9735)

- [cli/engine] The engine will emit a warning of a key given in additional secret outputs doesn't match any of the property keys on the resources.
  [#9750](https://github.com/pulumi/pulumi/pull/9750)

- [sdk/go] Add `CompositeInvoke` function, like `Composite` but for `InvokeOption`.
  [#9752](https://github.com/pulumi/pulumi/pull/9752)

- [cli] The `gcpkms://` now supports the same credentials resolution mechanism as the state store, including the `GOOGLE_CREDENTIALS`.`
  [#6379](https://github.com/pulumi/pulumi/pull/6379)

- [yaml] [Updates Pulumi YAML to v0.5.1](https://github.com/pulumi/pulumi-yaml/releases/tag/v0.5.1),
  containing bug fixes, new functions, diagnostics and validation. Fixes support for using providers
  such as `awsx`.
  [#9797](https://github.com/pulumi/pulumi/pull/9797)

### Bug Fixes

- [sdk/nodejs] Fix a crash due to dependency cycles from component resources.
  [#9683](https://github.com/pulumi/pulumi/pull/9683)

- [cli/about] Make `pulumi about` aware of the YAML and Java runtimes.
  [#9745](https://github.com/pulumi/pulumi/pull/9745)

- [cli/engine] Fix a panic deserializing resource plans without goals.
  [#9749](https://github.com/pulumi/pulumi/pull/9749)

- [cli/engine] Provide a sorting for plugins of equivalent version.
  [#9761](https://github.com/pulumi/pulumi/pull/9761)

- [cli/backend] Fix degraded performance in filestate backend
  [#9777](https://github.com/pulumi/pulumi/pull/9777)
  [#9796](https://github.com/pulumi/pulumi/pull/9796)

- [engine] Engine correctly the number of bytes written to a TAR archive is what was expected.
  [#9792](https://github.com/pulumi/pulumi/pull/9792)

## 3.33.2 (2022-05-27)

### Improvements

- [cli] `pulumi logout` now prints a confirmation message that it logged out.
  [#9641](https://github.com/pulumi/pulumi/pull/9641)

- [cli/backend] Add gzip compression to filestate backend. Compression can be enabled via `PULUMI_SELF_MANAGED_STATE_GZIP=true`. Special thanks to @awoimbee for the initial PR.
  [#9610](https://github.com/pulumi/pulumi/pull/9610)

- [sdk/nodejs] Lazy load inflight context to remove module import side-effect.
  [#9375](https://github.com/pulumi/pulumi/issues/9375)

### Bug Fixes

- [sdk/python] Fix spurious diffs causing an "update" on resources created by dynamic providers.
  [#9656](https://github.com/pulumi/pulumi/pull/9656)

- [sdk/python] Do not depend on the children of remote component resources.
  [#9665](https://github.com/pulumi/pulumi/pull/9665)

- [codegen/nodejs] Emit the "package.json".pulumi.server as "server" correctly. Previously, "pluginDownloadURL" was emitted but never read.
  [#9662](https://github.com/pulumi/pulumi/pull/9662)

- [cli] Fix panic in `pulumi console` when no stack is selected.
  [#9594](https://github.com/pulumi/pulumi/pull/9594)

- [cli] Engine now correctly tracks that resource reads have unique URNs.
  [#9516](https://github.com/pulumi/pulumi/pull/9516)

- [sdk/python] Fixed bug in automation API that invoked Pulumi with malformed arguments.
  [#9607](https://github.com/pulumi/pulumi/pull/9607)

- [cli/backend] Fix a panic in the filestate backend when renaming history files.
  [#9673](https://github.com/pulumi/pulumi/pull/9673)

- [sdk/python] Pin protobuf library to <4.
  [#9696](https://github.com/pulumi/pulumi/pull/9696)

- [sdk/proto] Inline dockerfile used to generate protobuf code.
  [#9700](https://github.com/pulumi/pulumi/pull/9700)

## 3.33.1 (2022-05-19)

### Improvements

- [cli] Add `--stack` to `pulumi about`.
  [#9518](https://github.com/pulumi/pulumi/pull/9518)

- [sdk/dotnet] Bumped several dependency versions to avoid pulling packages with known vulnerabilities.
  [#9591](https://github.com/pulumi/pulumi/pull/9591)

- [cli] Updated gocloud.dev to 0.24.0, which adds support for using AWS SDK v2. It enables users to pass an AWS profile to the `awskms` secrets provider url (i.e. `awskms://alias/pulumi?awssdk=v2&region=eu-west-1&profile=aws-prod`)
  [#9590](https://github.com/pulumi/pulumi/pull/9590)

- [sdk/nodejs] Lazy load V8 inspector session to remove module import side-effect [#9375](https://github.com/pulumi/pulumi/issues/9375)

### Bug Fixes

- [cli] The PULUMI_CONFIG_PASSPHRASE environment variables can be empty, this is treated different to being unset.
  [#9568](https://github.com/pulumi/pulumi/pull/9568)

- [codegen/python] Fix importing of enum types from other packages.
  [#9579](https://github.com/pulumi/pulumi/pull/9579)

- [cli] Fix panic in `pulumi console` when no stack is selected.
  [#9594](https://github.com/pulumi/pulumi/pull/9594)


- [auto/python] - Fix text color argument being ignored during stack     operations.
  [#9615](https://github.com/pulumi/pulumi/pull/9615)

## 3.33.0 (2022-05-19)

Replaced by 3.33.1 during release process.

## 3.32.1 (2022-05-05)

### Improvements

- [cli/plugins] The engine will try to lookup the latest version of plugins if the program doesn't specify a version to use.
  [#9537](https://github.com/pulumi/pulumi/pull/9537)
### Bug Fixes

- [cli] Fix an issue using PULUMI_CONFIG_PASSPHRASE_FILE.
  [#9540](https://github.com/pulumi/pulumi/pull/9540)

- [cli/display] Avoid an assert in the table display logic.
  [#9543](https://github.com/pulumi/pulumi/pull/9543)

## 3.32.0 (2022-05-04)

### Improvements

- Pulumi Java support
- Pulumi YAML support

## 3.31.1 (2022-05-03)

### Improvements

- [dotnet] No longer roundtrips requests for the stack URN via the engine.
  [#9515](https://github.com/pulumi/pulumi/pull/9515)

### Bug Fixes

- [codegen/go] Enable obtaining resource outputs off a ResourceOutput.
  [#9513](https://github.com/pulumi/pulumi/pull/9513)

- [codegen/go] Ensure that "plain" generates shallowly plain types.
  [#9512](https://github.com/pulumi/pulumi/pull/9512)

- [codegen/nodejs] Fix enum naming when the enum name starts with `_`.
  [#9453](https://github.com/pulumi/pulumi/pull/9453)

- [cli] Empty passphrases environment variables are now treated as if the variable was not set.
  [#9490](https://github.com/pulumi/pulumi/pull/9490)

- [sdk/go] Fix awaits for outputs containing resources.
  [#9106](https://github.com/pulumi/pulumi/pull/9106)

- [cli] Decode YAML mappings with numeric keys during diff.
  [#9502](https://github.com/pulumi/pulumi/pull/9503)

- [cli] Fix an issue with explicit and default organization names in `pulumi new`
  [#9514](https://github.com/pulumi/pulumi/pull/9514)

## 3.31.0 (2022-04-29)

### Improvements

- [auto/*] Add `--save-plan` and `--plan` options to automation API.
  [#9391](https://github.com/pulumi/pulumi/pull/9391)

- [cli] "down" is now treated as an alias of "destroy".
  [#9458](https://github.com/pulumi/pulumi/pull/9458)

- [go] Add `Composite` resource option allowing several options to be encapsulated into a "single" option.
  [#9459](https://github.com/pulumi/pulumi/pull/9459)

- [codegen] Support all [Asset and Archive](https://www.pulumi.com/docs/intro/concepts/assets-archives/) types.
  [#9463](https://github.com/pulumi/pulumi/pull/9463)

- [cli] Display JSON/YAML property values as objects for creates, sames, and deletes.
  [#9484](https://github.com/pulumi/pulumi/pull/9484)

### Bug Fixes

- [codegen/go] Ensure that plain properties are plain.
  [#9430](https://github.com/pulumi/pulumi/pull/9430)
  [#9488](https://github.com/pulumi/pulumi/pull/9488)

- [cli] Fixed some context leaks where shutdown code wasn't correctly called.
  [#9438](https://github.com/pulumi/pulumi/pull/9438)

- [cli] Do not render array diffs for unchanged elements without recorded values.
  [#9448](https://github.com/pulumi/pulumi/pull/9448)

- [auto/go] Fixed the exit code reported by `runPulumiCommandSync` to be zero if the command runs successfully. Previously it returned -2 which could lead to confusing messages if the exit code was used for other errors, such as in `Stack.Preview`.
  [#9443](https://github.com/pulumi/pulumi/pull/9443)

- [auto/go] Fixed a race condition that could cause `Preview` to fail with "failed to get preview summary".
  [#9467](https://github.com/pulumi/pulumi/pull/9467)

- [backend/filestate] Fix a bug creating `stack.json.bak` files.
  [#9476](https://github.com/pulumi/pulumi/pull/9476)

## 3.30.0 (2022-04-20)

### Improvements

- [cli] Split invoke request protobufs, as monitors and providers take different arguments.
  [#9323](https://github.com/pulumi/pulumi/pull/9323)

- [providers] - gRPC providers can now support an Attach method for debugging. The engine will attach to providers listed in the PULUMI_DEBUG_PROVIDERS environment variable. This should be of the form "providerName:port,otherProvider:port".
  [#8979](https://github.com/pulumi/pulumi/pull/8979)

### Bug Fixes

- [cli/plugin] - Dynamic provider binaries will now be found even if pulumi/bin is not on $PATH.
  [#9396](https://github.com/pulumi/pulumi/pull/9396)

- [sdk/go] - Fail appropriatly for `config.Try*` and `config.Require*` where the
  key is present but of the wrong type.
  [#9407](https://github.com/pulumi/pulumi/pull/9407)

## 3.29.1 (2022-04-13)

### Improvements

- [cli] - Installing of language specific project dependencies is now managed by the language plugins, not the pulumi cli.
  [#9294](https://github.com/pulumi/pulumi/pull/9294)

- [cli] Warn users when there are pending operations but proceed with deployment
  [#9293](https://github.com/pulumi/pulumi/pull/9293)

- [cli] Display more useful diffs for secrets that are not primitive values
  [#9351](https://github.com/pulumi/pulumi/pull/9351)

- [cli] - Warn when `additionalSecretOutputs` is used to mark the `id` property as secret.
  [#9360](https://github.com/pulumi/pulumi/pull/9360)

- [cli] Display richer diffs for texutal property values.
  [#9376](https://github.com/pulumi/pulumi/pull/9376)

- [cli] Display richer diffs for JSON/YAML property values.
  [#9380](https://github.com/pulumi/pulumi/pull/9380)

### Bug Fixes

- [codegen/node] - Fix an issue with escaping deprecation messages.
  [#9371](https://github.com/pulumi/pulumi/pull/9371)

- [cli] - StackReferences will now correctly use the service bulk decryption end point.
  [#9373](https://github.com/pulumi/pulumi/pull/9373)

## 3.28.0 (2022-04-01)

### Improvements

- When a resource is aliased to an existing resource with a different URN, only store
  the alias of the existing resource in the statefile rather than storing all possible
  aliases.
  [#9288](https://github.com/pulumi/pulumi/pull/9288)

- Clear pending operations during `pulumi refresh` or `pulumi up -r`.
  [#8435](https://github.com/pulumi/pulumi/pull/8435)

- [cli] - `pulumi whoami --verbose` and `pulumi about` include a list of the current users organizations.
  [#9211](https://github.com/pulumi/pulumi/pull/9211)

### Bug Fixes

- [codegen/go] - Fix Go SDK function output to check for errors
  [pulumi-aws#1872](https://github.com/pulumi/pulumi-aws/issues/1872)

- [cli/engine] - Fix a panic due to `Check` returning nil while using update plans.
  [#9304](https://github.com/pulumi/pulumi/pull/9304)

## 3.27.0 (2022-03-24)

### Improvements

- [cli] - Implement `pulumi stack unselect`.
  [#9179](https://github.com/pulumi/pulumi/pull/9179)

- [language/dotnet] - Updated Pulumi dotnet packages to use grpc-dotnet instead of grpc.
  [#9149](https://github.com/pulumi/pulumi/pull/9149)

- [cli/config] - Rename the `config` property in `Pulumi.yaml` to `stackConfigDir`. The `config` key will continue to be supported.
  [#9145](https://github.com/pulumi/pulumi/pull/9145)

- [cli/plugins] Add support for downloading plugin from private Pulumi GitHub releases. This also drops the use of the `GITHUB_ACTOR` and `GITHUB_PERSONAL_ACCESS_TOKEN` environment variables for authenticating to github. Only `GITHUB_TOKEN` is now used, but this can be set to a personal access token.
  [#9185](https://github.com/pulumi/pulumi/pull/9185)

- [cli] - Speed up `pulumi stack --show-name` by skipping unneeded snapshot loading.
  [#9199](https://github.com/pulumi/pulumi/pull/9199)

- [cli/plugins] - Improved error message for missing plugins.
  [#5208](https://github.com/pulumi/pulumi/pull/5208)

- [sdk/nodejs] - Take engines property into account when engine-strict appear in npmrc file
  [#9249](https://github.com/pulumi/pulumi/pull/9249)

### Bug Fixes

- [sdk/nodejs] - Fix uncaught error "ENOENT: no such file or directory" when an error occurs during the stack up.
  [#9065](https://github.com/pulumi/pulumi/issues/9065)

- [sdk/nodejs] - Fix uncaught error "ENOENT: no such file or directory" when an error occurs during the stack preview.
  [#9272](https://github.com/pulumi/pulumi/issues/9272)

- [sdk/go] - Fix a panic in `pulumi.All` when using pointer inputs.
  [#9197](https://github.com/pulumi/pulumi/issues/9197)

- [cli/engine] - Fix a panic due to passing `""` as the ID for a resource read.
  [#9243](https://github.com/pulumi/pulumi/pull/9243)

- [cli/engine] - Fix a panic due to `Check` failing while using update plans.
  [#9254](https://github.com/pulumi/pulumi/pull/9254)

- [cli] - Stack names correctly take `org set-default` into account when printing.
  [#9240](https://github.com/pulumi/pulumi/pull/9240)

## 3.26.1 (2022-03-09)

### Improvements

### Bug Fixes

- [cli/new] Fix an error message when the project name picked by default was already used.
  [#9156](https://github.com/pulumi/pulumi/pull/9156)

## 3.26.0 (2022-03-09)

### Improvements

- [area/cli] - Implemented `state rename` command.
  [#9098](https://github.com/pulumi/pulumi/pull/9098)

- [cli/plugins] `pulumi plugin install` can now look up the latest version of plugins on GitHub releases.
  [#9012](https://github.com/pulumi/pulumi/pull/9012)

- [cli/backend] - `pulumi cancel` is now supported for the file state backend.
  [#9100](https://github.com/pulumi/pulumi/pull/9100)

- [cli/import] - The import command no longer errors if resource properties do not validate. Instead the
  engine warns about property issues returned by the provider but then continues with the import and codegen
  as best it can. This should result in more resources being imported to the pulumi state and being able to
  generate some code, at the cost that the generated code may not work as is in an update. Users will have to
  edit the code to successfully run.
  [#8922](https://github.com/pulumi/pulumi/pull/8922)

- [cli/import] - Code generation in `pulumi import` can now be disabled with the `--generate-code=false` flag.
  [#9141](https://github.com/pulumi/pulumi/pull/9141)

### Bug Fixes

- [sdk/python] - Fix build warnings. See
  [#9011](https://github.com/pulumi/pulumi/issues/9011) for more details.
  [#9139](https://github.com/pulumi/pulumi/pull/9139)

- [cli/backend] - Fixed an issue with non-atomicity when saving file state stacks.
  [#9122](https://github.com/pulumi/pulumi/pull/9122)

- [sdk/go] - Fixed an issue where the RetainOnDelete resource option is not applied.
  [#9147](https://github.com/pulumi/pulumi/pull/9147)

## 3.25.1 (2022-03-2)

### Improvements

### Bug Fixes

- [sdk/nodejs] - Fix Node `fs.rmdir` DeprecationWarning for Node JS 15.X+
  [#9044](https://github.com/pulumi/pulumi/pull/9044)

- [engine] - Fix deny default provider handling for Invokes and Reads.
  [#9067](https://github.com/pulumi/pulumi/pull/9067)

- [codegen/go] - Fix secret codegen for input properties
  [#9052](https://github.com/pulumi/pulumi/pull/9052)

- [sdk/nodejs] - `PULUMI_NODEJS_TSCONFIG_PATH` is now explicitly passed to tsnode for the tsconfig file.
  [#9062](https://github.com/pulumi/pulumi/pull/9062)

## 3.25.0 (2022-02-23)

### Improvements

- [codegen/go] - Add GenerateProgramWithOpts function to enable configurable codegen options.
  [#8997](https://github.com/pulumi/pulumi/pull/8997)

- [cli] -  Enabled dot spinner for non-interactive mode
  [#8996](https://github.com/pulumi/pulumi/pull/8996)

- [sdk] - Add `RetainOnDelete` as a resource option.
  [#8746](https://github.com/pulumi/pulumi/pull/8746)

- [cli] - Adding `completion` as an alias to `gen-completion`
  [#9006](https://github.com/pulumi/pulumi/pull/9006)

- [cli/plugins] Add support for downloading plugin from private GitHub releases.
  [#8944](https://github.com/pulumi/pulumi/pull/8944)

### Bug Fixes

- [sdk/go] - Normalize merge behavior for `ResourceOptions`, inline
  with other SDKs. See https://github.com/pulumi/pulumi/issues/8796 for more
  details.
  [#8882](https://github.com/pulumi/pulumi/pull/8882)

- [sdk/go] - Correctly parse GoLang version.
  [#8920](https://github.com/pulumi/pulumi/pull/8920)

- [sdk/go] - Fix git initialization in git_test.go
  [#8924](https://github.com/pulumi/pulumi/pull/8924)

- [cli/go] - Fix git initialization in util_test.go
  [#8924](https://github.com/pulumi/pulumi/pull/8924)

- [sdk/nodejs] - Fix nodejs function serialization module path to comply with package.json
  exports if exports is specified.
  [#8893](https://github.com/pulumi/pulumi/pull/8893)

- [cli/python] - Parse a larger subset of PEP440 when guessing Pulumi package versions.
  [#8958](https://github.com/pulumi/pulumi/pull/8958)

- [sdk/nodejs] - Allow disabling TypeScript typechecking
  [#8981](https://github.com/pulumi/pulumi/pull/8981)

- [cli/backend] - Revert a change to file state locking that was causing stacks to stay locked.
  [#8995](https://github.com/pulumi/pulumi/pull/8995)

- [cli] - Fix passphrase secrets provider prompting.
  [#8986](https://github.com/pulumi/pulumi/pull/8986)

- [cli] - Fix an assert when replacing protected resources.
  [#9004](https://github.com/pulumi/pulumi/pull/9004)

## 3.24.1 (2022-02-4)

### Bug Fixes

- [release] - Update .gitignore to allow for a clean git repository for release.
  [#8932](https://github.com/pulumi/pulumi/pull/8932)

## 3.24.0 (2022-02-4)

### Improvements

- [codegen/go] - Implement go type conversions for optional string, boolean, int, and float32
  arguments, and changes our behavior for optional spilling from variable declaration hoisting to
  instead rewrite as calls to these functions. Fixes #8821.
  [#8839](https://github.com/pulumi/pulumi/pull/8839)

- [sdk/go] Added new conversion functions for Read methods on resources exported at the top level
  of the Pulumi sdk. They are `StringRef`, `BoolRef`, `IntRef`, and `Float64Ref`. They are used for
  creating a pointer to the type they name, e.g.: StringRef takes `string` and returns `*string`.
  Data source methods which take optional strings, bools, ints, and float64 values can be set to
  the return value of these functions. These functions will appear in generated programs as well as
  future docs updates.

- [sdk/nodejs] - Fix resource plugins advertising a `pluginDownloadURL` not being downloaded. This
  should allow resource plugins published via boilerplates to find and consume plugins published
  outside the registry. See: https://github.com/pulumi/pulumi/issues/8890 for the tracking issue to
  document this feature.

- [cli] Experimental support for update plans. Only enabled when PULUMI_EXPERIMENTAL is
  set. This enables preview to save a plan of what the engine expects to happen in a file
  with --save-plan. That plan can then be read in by up with --plan and is used to ensure
  only the expected operations happen.
  [#8448](https://github.com/pulumi/pulumi/pull/8448)

- [codegen] - Add language option to make codegen respect the `Version` field in
  the Pulumi package schema.
  [#8881](https://github.com/pulumi/pulumi/pull/8881)

- [cli] - Support wildcards for `pulumi up --target <urn>` and similar commands.
  [#8883](https://github.com/pulumi/pulumi/pull/8883).

- [cli/import] - The import command now takes an extra argument --properties to instruct the engine which
  properties to use for the import. This can be used to import resources which the engine couldn't automaticly
  infer the correct property set for.
  [#8846](https://github.com/pulumi/pulumi/pull/8846)

- [cli] Ensure defaultOrg is used as part of any stack name
  [#8903](https://github.com/pulumi/pulumi/pull/8903)

### Bug Fixes

- [codegen] - Correctly handle third party resource imports.
  [#8861](https://github.com/pulumi/pulumi/pull/8861)

- [sdk/dotnet] - Normalize merge behavior for ComponentResourceOptions, inline
  with other SDKs. See https://github.com/pulumi/pulumi/issues/8796 for more
  details.
  [#8838](https://github.com/pulumi/pulumi/pull/8838)

- [codegen/nodejs] - Respect compat modes when referencing external types.
  [#8850](https://github.com/pulumi/pulumi/pull/8850)

- [cli] The engine will allow a resource to be replaced if either it's old or new state
  (or both) is not protected.
  [#8873](https://github.com/pulumi/pulumi/pull/8873)

- [cli] - Fixed CLI duplicating prompt question.
  [#8858](https://github.com/pulumi/pulumi/pull/8858)

- [cli] - `pulumi plugin install --reinstall` now always reinstalls plugins.
  [#8892](https://github.com/pulumi/pulumi/pull/8892)

- [codegen/go] - Honor import aliases for external types/resources.
  [#8833](https://github.com/pulumi/pulumi/pull/8833)

- [codegen/python] - Correctly reference external types/resources with same module name.
  [#8910](https://github.com/pulumi/pulumi/pull/8910)

- [sdk/nodejs] - Correctly pickup provider as a member of providers.
  [#8923](https://github.com/pulumi/pulumi/pull/8923)

## 3.23.2 (2022-01-28)

## Bug Fixes

- [sdk/{nodejs,python}] - Remove sequence numbers from the dynamic provider interfaces.
  [#8849](https://github.com/pulumi/pulumi/pull/8849)

## 3.23.0 (2022-01-26)

### Improvements

- [codegen/dotnet] - Add C# extension `rootNamespace`, allowing the user to
  replace `Pulumi` as the default C# global namespace in generated programs.
  The `Company` and `Author` fields of the .csproj file are now driven by
  `schema.publisher`.
  [#8735](https://github.com/pulumi/pulumi/pull/8735)

- [cli] Download provider plugins from GitHub Releases
  [#8785](https://github.com/pulumi/pulumi/pull/8785)

- [cli] Using a decryptAll functionality when deserializing a deployment. This will allow
  decryption of secrets stored in the Pulumi Service backend to happen in bulk for
  performance increase
  [#8676](https://github.com/pulumi/pulumi/pull/8676)

- [sdk/dotnet] - Changed `Output<T>.ToString()` to return an informative message rather than just "Output`1[X]"
  [#8767](https://github.com/pulumi/pulumi/pull/8767)

- [cli] Add the concept of sequence numbers to the engine and resource provider interface.
  [#8631](https://github.com/pulumi/pulumi/pull/8631)

- [common] Allow names with hyphens.

- [cli] - Add support for overriding plugin download URLs.
  [#8798](https://github.com/pulumi/pulumi/pull/8798)

- [automation] - Add `color` option to stack up, preview, refresh, and destroy commands.
  [#8811](https://github.com/pulumi/pulumi/pull/8811)

- [sdk/nodejs] - Support top-level default exports in ESM.
  [#8766](https://github.com/pulumi/pulumi/pull/8766)

- [cli] - Allow disabling default providers via the Pulumi config.
  [#8829](https://github.com/pulumi/pulumi/pull/8829)

- [cli] Add better error message for pulumi service rate limit responses
  [#7963](https://github.com/pulumi/pulumi/issues/7963)

### Bug Fixes

- [sdk/{python,nodejs}] - Prevent `ResourceOptions.merge` from promoting between the
  `.provider` and `.providers` fields. This changes the general behavior of merging
  for `.provider` and `.providers`, as described in [#8796](https://github.com/pulumi/pulumi/issues/8796).
  Note that this is a breaking change in two ways:
    1. Passing a provider to a custom resource of the wrong package now
       produces a `ValueError`. In the past it would send to the provider, and
       generally crash the provider.
    2. Merging two `ResourceOptions` with `provider` set no longer hoists to `providers`.
       One `provider` will now take priority over the other. The new behavior reflects the
       common case for `ResourceOptions.merge`. To restore the old behavior, replace
       `ResourceOptions(provider=FooProvider).merge(ResourceOptions(provider=BarProvider))`
       with `ResourceOptions(providers=[FooProvider]).merge(ResourceOptions(providers=[BarProvider]))`.
  [#8770](https://github.com/pulumi/pulumi/pull/8770)

- [codegen/nodejs] - Generate an install script that runs `pulumi plugin install` with
  the `--server` flag when necessary.
  [#8730](https://github.com/pulumi/pulumi/pull/8730)

- [cli] The engine will no longer try to replace resources that are protected as that entails a delete.
  [#8810](https://github.com/pulumi/pulumi/pull/8810)

- [codegen/pcl] - Fix handling of function invokes without args
  [#8805](https://github.com/pulumi/pulumi/pull/8805)

## 3.22.1 (2022-01-14)

### Improvements

- [sdk/dotnet] - Add `PluginDownloadURL` as a resource option. When provided by
  the schema, `PluginDownloadURL` will be baked into `new Resource` and `Invoke`
  requests in generated SDKs.
  [#8739](https://github.com/pulumi/pulumi/pull/8739)

- [sdk] - Allow property paths to accept `[*]` as sugar for `["*"]`.
  [#8743](https://github.com/pulumi/pulumi/pull/8743)

- [sdk/dotnet] Add `Union.Bimap` function for converting both sides of a union at once.
  [#8733](https://github.com/pulumi/pulumi/pull/8733)

### Bug Fixes

- [sdk/dotnet] Allow `Output<Union>` to be converted to `InputUnion`.
  [#8733](https://github.com/pulumi/pulumi/pull/8733)

- [cli/config] - Revert number handling in `pulumi config`.
  [#8754](https://github.com/pulumi/pulumi/pull/8754)

## 3.22.0 (2022-01-12)

### Improvements

- [sdk/{nodejs,go,python}] - Add `PluginDownloadURL` as a resource option. When provided by
  the schema, `PluginDownloadURL` will be baked into `new Resource` and `Invoke`
  requests in generated SDKs.
  [#8698](https://github.com/pulumi/pulumi/pull/8698)
  [#8690](https://github.com/pulumi/pulumi/pull/8690)
  [#8692](https://github.com/pulumi/pulumi/pull/8692)

### Bug Fixes

- [auto/python] - Fixes an issue with exception isolation in a
  sequence of inline programs that caused all inline programs to fail
  after the first one failed
  [#8693](https://github.com/pulumi/pulumi/pull/8693)

## 3.21.1 (2022-01-07)

### Improvements

- [sdk/go] - Add `PluginDownloadURL` as a resource option.
  [#8555](https://github.com/pulumi/pulumi/pull/8555)

- [sdk/go] - Allow users to override enviromental variables for `GetCommandResults`.
  [#8610](https://github.com/pulumi/pulumi/pull/8610)

- [sdk/nodejs] Support using native ES modules as Pulumi scripts
  [#7764](https://github.com/pulumi/pulumi/pull/7764)

- [sdk/nodejs] Support a `nodeargs` option for passing `node` arguments to the Node language host
  [#8655](https://github.com/pulumi/pulumi/pull/8655)

### Bug Fixes

- [cli/engine] - Fix [#3982](https://github.com/pulumi/pulumi/issues/3982), a bug
  where the engine ignored the final line of stdout/stderr if it didn't terminate
  with a newline.
  [#8671](https://github.com/pulumi/pulumi/pull/8671)

- [nodejs/sdk] - GetRequiredPlugins: Return plugins even when there're errors.
  [#8699](https://github.com/pulumi/pulumi/pull/8699)

## 3.21.0 (2021-12-29)

### Improvements

- [engine] - Interpret `pluginDownloadURL` as the provider host url when
  downloading plugins.
  [#8544](https://github.com/pulumi/pulumi/pull/8544)

- [sdk/dotnet] - `InputMap` and `InputList` can now be initialized
  with any value that implicitly converts to the collection type.
  These values are then automatically appended, for example:

        var list = new InputList<string>
        {
            "V1",
            Output.Create("V2"),
            new[] { "V3", "V4" },
            new List<string> { "V5", "V6" },
            Output.Create(ImmutableArray.Create("V7", "V8"))
        };

  This feature simplifies the syntax for constructing resources and
  specifying resource options such as the `DependsOn` option.

  [#8498](https://github.com/pulumi/pulumi/pull/8498)

### Bug Fixes

- [sdk/python] - Fixes an issue with stack outputs persisting after
  they are removed from the Pulumi program
  [#8583](https://github.com/pulumi/pulumi/pull/8583)

- [auto/*] - Fixes `stack.setConfig()` breaking when trying to set
  values that look like flags (such as `-value`)
  [#8518](https://github.com/pulumi/pulumi/pull/8614)

- [sdk/dotnet] - Don't throw converting value types that don't match schema
  [#8628](https://github.com/pulumi/pulumi/pull/8628)

- [sdk/{go,nodejs,dotnet,python}] - Compute full set of aliases when both parent and child are aliased.
  [#8627](https://github.com/pulumi/pulumi/pull/8627)

- [cli/import] - Fix import of resource with non-identifier map keys
  [#8645](https://github.com/pulumi/pulumi/pull/8645)

- [backend/filestate] - Allow preview on locked stack
  [#8642](https://github.com/pulumi/pulumi/pull/8642)

## 3.20.0 (2021-12-16)

### Improvements

- [codegen/go] - Do not generate unreferenced input types by default.
  [#7943](https://github.com/pulumi/pulumi/pull/7943)

- [codegen/go] - Simplify the application of object defaults in generated SDKs.
  [#8539](https://github.com/pulumi/pulumi/pull/8539)

- [codegen/{python,dotnet}] - Emit `pulumi-plugin.json` unconditionally.
  [#8527](https://github.com/pulumi/pulumi/pull/8527)
  [#8532](https://github.com/pulumi/pulumi/pull/8532)

- [sdk/python] - Lookup Pulumi packages by searching for `pulumi-plugin.json`.
  Pulumi packages need not be prefixed by `pulumi-` anymore.
  [#8515](https://github.com/pulumi/pulumi/pull/8515)

- [sdk/go] - Lookup packages by searching for `pulumi-plugin.json`.
  Pulumi packages need not be prefixed by `github.com/pulumi/pulumi-` anymore.
  [#8516](https://github.com/pulumi/pulumi/pull/8516)

- [sdk/dotnet] - Lookup packages by searching for `pulumi-plugin.json`.
  Pulumi packages need not be prefixed by `Pulumi.` anymore.
  [#8517](https://github.com/pulumi/pulumi/pull/8517)

- [sdk/go] - Emit `pulumi-plugin.json`
  [#8530](https://github.com/pulumi/pulumi/pull/8530)

- [cli] - Always use locking in filestate backends. This feature was
  previously disabled by default and activated by setting the
  `PULUMI_SELF_MANAGED_STATE_LOCKING=1` environment variable.
  [#8565](https://github.com/pulumi/pulumi/pull/8565)

- [{cli,auto}] - Exclude language plugins from `PULUMI_IGNORE_AMBIENT_PLUGINS`.
  [#8576](https://github.com/pulumi/pulumi/pull/8576)

- [sdk/dotnet] - Fixes a rare race condition that sporadically caused
  NullReferenceException to be raised when constructing resources
  [#8495](https://github.com/pulumi/pulumi/pull/8495)

- [cli] Log secret decryption events when a project uses the Pulumi Service and a 3rd party secrets provider
  [#8563](https://github.com/pulumi/pulumi/pull/8563)

- [schema] Do not validate against the metaschema in ImportSpec. Clients that need to
  validate input schemas should use the BindSpec API instead.
  [#8543](https://github.com/pulumi/pulumi/pull/8543)

### Bug Fixes

- [codegen/schema] - Error on type token names that are not allowed (schema.Name
  or specified in allowedPackageNames).
  [#8538](https://github.com/pulumi/pulumi/pull/8538)
  [#8558](https://github.com/pulumi/pulumi/pull/8558)

- [codegen/go] - Fix `ElementType` for nested collection input and output types.
  [#8535](https://github.com/pulumi/pulumi/pull/8535)

- [{codegen,sdk}/{python,dotnet,go}] - Use `pulumi-plugin.json` rather than `pulumiplugin.json`.
  [#8593](https://github.com/pulumi/pulumi/pull/8593)

## 3.19.0 (2021-12-01)

### Improvements

- [codegen/go] - Remove `ResourcePtr` types from generated SDKs. Besides being
  unnecessary--`Resource` types already accommodate `nil` to indicate the lack of
  a value--the implementation of `Ptr` types for resources was incorrect, making
  these types virtually unusable in practice.
  [#8449](https://github.com/pulumi/pulumi/pull/8449)

- [cli] - Allow interpolating plugin custom server URLs.
  [#8507](https://github.com/pulumi/pulumi/pull/8507)

### Bug Fixes

- [cli/engine] - Accurately computes the fields changed when diffing with unhelpful providers. This
  allows the `replaceOnChanges` feature to be respected for all providers.
  [#8488](https://github.com/pulumi/pulumi/pull/8488)

- [codegen/go] - Respect default values in Pulumi object types.
  [#8411](https://github.com/pulumi/pulumi/pull/8400)

## 3.18.1 (2021-11-22)

### Improvements

- [cli] - When running `pulumi new https://github.com/name/repo`, check
  for branch `main` if branch `master` doesn't exist.
  [#8463](https://github.com/pulumi/pulumi/pull/8463)

- [codegen/python] - Program generator now uses `fn_output` forms where
  appropriate, simplifying auto-generated examples.
  [#8433](https://github.com/pulumi/pulumi/pull/8433)

- [codegen/go] - Program generator now uses fnOutput forms where
  appropriate, simplifying auto-generated examples.
  [#8431](https://github.com/pulumi/pulumi/pull/8431)

- [codegen/dotnet] - Program generator now uses `Invoke` forms where
  appropriate, simplifying auto-generated examples.
  [#8432](https://github.com/pulumi/pulumi/pull/8432)

### Bug Fixes

- [cli/nodejs] - Allow specifying the tsconfig file used in Pulumi.yaml.
  [#8452](https://github.com/pulumi/pulumi/pull/8452)

- [codegen/nodejs] - Respect default values in Pulumi object types.
  [#8400](https://github.com/pulumi/pulumi/pull/8400)

- [sdk/python] - Correctly handle version checking python virtual environments.
  [#8465](https://github.com/pulumi/pulumi/pull/8465)

- [cli] - Catch expected errors in stacks with filestate backends.
  [#8455](https://github.com/pulumi/pulumi/pull/8455)

- [sdk/dotnet] - Do not attempt to serialize unknown values.
  [#8475](https://github.com/pulumi/pulumi/pull/8475)

## 3.18.0 (2021-11-17)

### Improvements
- [ci] - Adds CI detector for Buildkite
  [#7933](https://github.com/pulumi/pulumi/pull/7933)

- [cli] - Add `--exclude-protected` flag to `pulumi destroy`.
  [#8359](https://github.com/pulumi/pulumi/pull/8359)

- [cli] Add the ability to use `pulumi org set [name]` to set a default org
  to use when creating a stacks in the Pulumi Service backend or self-hosted Service.
  [#8352](https://github.com/pulumi/pulumi/pull/8352)

- [schema] Add IsOverlay option to disable codegen for particular types.
  [#8338](https://github.com/pulumi/pulumi/pull/8338)
  [#8425](https://github.com/pulumi/pulumi/pull/8425)

- [sdk/dotnet] - Marshal output values.
  [#8316](https://github.com/pulumi/pulumi/pull/8316)

- [sdk/python] - Unmarshal output values in component provider.
  [#8212](https://github.com/pulumi/pulumi/pull/8212)

- [sdk/nodejs] - Unmarshal output values in component provider.
  [#8205](https://github.com/pulumi/pulumi/pull/8205)

- [sdk/nodejs] - Allow returning failures from Call in the provider without setting result outputs.
  [#8424](https://github.com/pulumi/pulumi/pull/8424)

- [sdk/go] - Allow specifying Call failures from the provider.
  [#8424](https://github.com/pulumi/pulumi/pull/8424)

- [codegen/nodejs] - Program generator now uses `fnOutput` forms where
  appropriate, simplifying auto-generated examples.
  [#8434](https://github.com/pulumi/pulumi/pull/8434)

### Bug Fixes

- [engine] - Compute dependents correctly during targeted deletes.
  [#8360](https://github.com/pulumi/pulumi/pull/8360)

- [cli/engine] - Update command respects `--target-dependents`.
  [#8395](https://github.com/pulumi/pulumi/pull/8395)

- [docs] - Fix broken lists in dotnet docs.
  [docs#6558](https://github.com/pulumi/docs/issues/6558)

## 3.17.1 (2021-11-09)

### Improvements

- [codegen/docs] Edit docs codegen to document `$fnOutput` function
  invoke forms in API documentation.
  [#8287](https://github.com/pulumi/pulumi/pull/8287)

### Bug Fixes

- [automation/python] - Fix deserialization of events.
  [#8375](https://github.com/pulumi/pulumi/pull/8375)

- [sdk/dotnet] - Fixes failing preview for programs that call data
  sources (`F.Invoke`) with unknown outputs.
  [#8339](https://github.com/pulumi/pulumi/pull/8339)

- [programgen/go] - Don't change imported resource names.
  [#8353](https://github.com/pulumi/pulumi/pull/8353)

## 3.17.0 (2021-11-03)

### Improvements

- [cli] - Reformat error message string in `sdk/go/common/diag/errors.go`.
  [#8284](https://github.com/pulumi/pulumi/pull/8284)

- [cli] - Add `--json` flag to `up`, `destroy` and `refresh`.

  Passing the `--json` flag to `up`, `destroy` and `refresh` will stream JSON events from the engine to stdout.
  For `preview`, the existing functionality of outputting a JSON object at the end of preview is maintained.
  However, the streaming output can be extended to `preview` by using the `PULUMI_ENABLE_STREAMING_JSON_PREVIEW` environment variable.

  [#8275](https://github.com/pulumi/pulumi/pull/8275)

### Bug Fixes

- [sdk/go] - Respect implicit parents in alias resolution.
  [#8288](https://github.com/pulumi/pulumi/pull/8288)

- [sdk/python] - Expand dependencies when marshaling output values.
  [#8301](https://github.com/pulumi/pulumi/pull/8301)

- [codegen/go] - Interaction between the `plain` and `default` tags of a type.
  [#8254](https://github.com/pulumi/pulumi/pull/8254)

- [sdk/dotnet] - Fix a race condition when detecting exceptions in stack creation.
  [#8294](https://github.com/pulumi/pulumi/pull/8294)

- [sdk/go] - Fix regression marshaling assets/archives.
  [#8290](https://github.com/pulumi/pulumi/pull/8290)

- [sdk/dotnet] - Don't panic on schema mismatches.
  [#8286](https://github.com/pulumi/pulumi/pull/8286)

- [codegen/python] - Fixes issue with `$fn_output` functions failing in
  preview when called with unknown arguments.
  [#8320](https://github.com/pulumi/pulumi/pull/8320)

## 3.16.0 (2021-10-20)

### Improvements

- [codegen/dotnet] - Add helper function forms `$fn.Invoke` that
  accept `Input`s, return an `Output`, and wrap the underlying
  `$fn.InvokeAsync` call. This change addreses
  [#5758](https://github.com/pulumi/pulumi/issues/) for .NET, making
  it easier to compose functions/datasources with Pulumi resources.
  NOTE for resource providers: the generated code requires Pulumi .NET
  SDK 3.15 or higher.

  [#7899](https://github.com/pulumi/pulumi/pull/7899)

- [auto/dotnet] - Add `pulumi state delete` and `pulumi state unprotect` functionality
  [#8202](https://github.com/pulumi/pulumi/pull/8202)

## 3.15.0 (2021-10-14)

### Improvements

- [automation/python] - Use `rstrip` rather than `strip` for the sake of indentation
  [#8160](https://github.com/pulumi/pulumi/pull/8160)

- [codegen/nodejs] - Add helper function forms `$fnOutput` that accept
  `Input`s, return an `Output`, and wrap the underlying `$fn` call.
  This change addreses
  [#5758](https://github.com/pulumi/pulumi/issues/5758) for NodeJS,
  making it easier to compose functions/datasources with Pulumi
  resources.
  [#8047](https://github.com/pulumi/pulumi/pull/8047)

- [sdk/dotnet] - Update SDK to support the upcoming codegen feature that
  will enable functions to accept Outputs
  ([5758](https://github.com/pulumi/pulumi/issues/5758)). Specifically
  add `Pulumi.DeploymentInstance.Invoke` and remove the now redundant
  `Pulumi.Utilities.CodegenUtilities`.
  [#8142](https://github.com/pulumi/pulumi/pull/8142)

- [cli] - Upgrade CLI to go1.17
  [#8171](https://github.com/pulumi/pulumi/pull/8171)

- [codegen/go] Register input types for schema object types.
  [#7959](https://github.com/pulumi/pulumi/pull/7959)

- [codegen/go] Register input types for schema resource and enum types.
  [#8204]((https://github.com/pulumi/pulumi/pull/8204))

- [codegen/go] Add schema flag to disable registering input types.
  [#8198](https://github.com/pulumi/pulumi/pull/8198)

### Bug Fixes

- [codegen/go] - Use `importBasePath` before `name` if specified for name
  and path.
  [#8159](https://github.com/pulumi/pulumi/pull/8159)
  [#8187](https://github.com/pulumi/pulumi/pull/8187)

- [auto/go] - Mark entire exported map as secret if key in map is secret.
  [#8179](https://github.com/pulumi/pulumi/pull/8179)

## 3.14.0 (2021-10-06)

### Improvements

- [cli] - Differentiate in-progress actions by bolding output.
  [#7918](https://github.com/pulumi/pulumi/pull/7918)

- [CLI] Adding the ability to set `refresh: always` in an options object at a Pulumi.yaml level
  to allow a user to be able to always refresh their derivative stacks by default
  [#8071](https://github.com/pulumi/pulumi/pull/8071)

### Bug Fixes

- [codegen/go] - Fix generation of cyclic struct types.
  [#8049](https://github.com/pulumi/pulumi/pull/8049)

- [codegen/nodejs] - Fix type literal generation by adding
  disambiguating parens; previously nested types such as arrays of
  unions and optionals generated type literals that were incorrectly
  parsed by TypeScript precedence rules.

  NOTE for providers: using updated codegen may result in API changes
  that break existing working programs built against the older
  (incorrect) API declarations.

  [#8116](https://github.com/pulumi/pulumi/pull/8116)

- [auto/go] - Fix --target / --replace args
  [#8109](https://github.com/pulumi/pulumi/pull/8109)

- [sdk/python] - Fix deprecation warning when using python 3.10
  [#8129](https://github.com/pulumi/pulumi/pull/8129)

## 3.13.2 (2021-09-27)

**Please Note:** The v3.13.1 release failed in our build pipeline and was re-released as v3.13.2.

### Improvements

- [CLI] - Enable output values in the engine by default.
  [#8014](https://github.com/pulumi/pulumi/pull/8014)

### Bug Fixes

- [automation/python] - Fix a bug in printing `Stack` if no program is provided.
  [#8032](https://github.com/pulumi/pulumi/pull/8032)

- [codegen/schema] - Revert #7938.
  [#8035](https://github.com/pulumi/pulumi/pull/8035)

- [codegen/nodejs] - Correctly determine imports for functions.
  [#8038](https://github.com/pulumi/pulumi/pull/8038)

- [codegen/go] - Fix resolution of enum naming collisions.
  [#7985](https://github.com/pulumi/pulumi/pull/7985)

- [sdk/{nodejs,python}] - Fix errors when testing remote components with mocks.
  [#8053](https://github.com/pulumi/pulumi/pull/8053)

- [codegen/nodejs] - Fix generation of provider enum with environment variables.
  [#8051](https://github.com/pulumi/pulumi/pull/8051)

## 3.13.0 (2021-09-22)

### Improvements

- [sdk/go] - Improve error messages for (un)marshalling properties.
  [#7936](https://github.com/pulumi/pulumi/pull/7936)

- [sdk/go] - Initial support for (un)marshalling output values.
  [#7861](https://github.com/pulumi/pulumi/pull/7861)

- [sdk/go] - Add `RegisterInputType` and register built-in types.
  [#7928](https://github.com/pulumi/pulumi/pull/7928)

- [codegen] - Packages include `Package.Version` when provided.
  [#7938](https://github.com/pulumi/pulumi/pull/7938)

- [auto/*] - Fix escaped HTML characters from color directives in event stream.

  E.g. `"<{%reset%}>debug: <{%reset%}>"` -> `"<{%reset%}>debug: <{%reset%}>"`
  [#7998](https://github.com/pulumi/pulumi/pull/7998)

- [auto/*] - Allow eliding color directives from event logs by passing `NO_COLOR` env var.

  E.g. `"<{%reset%}>debug: <{%reset%}>"` -> `"debug: "`
  [#7998](https://github.com/pulumi/pulumi/pull/7998)

- [schema] The syntactical well-formedness of a package schema is now described
  and checked by a JSON schema metaschema.
  [#7952](https://github.com/pulumi/pulumi/pull/7952)

### Bug Fixes

- [codegen/schema] - Correct validation for Package
  [#7896](https://github.com/pulumi/pulumi/pull/7896)

- [cli] Use json.Unmarshal instead of custom parser
  [#7954](https://github.com/pulumi/pulumi/pull/7954)

- [sdk/{go,dotnet}] - Thread replaceOnChanges through Go and .NET
  [#7967](https://github.com/pulumi/pulumi/pull/7967)

- [codegen/nodejs] - Correctly handle hyphenated imports
  [#7993](https://github.com/pulumi/pulumi/pull/7993)

## 3.12.0 (2021-09-08)

### Improvements

- [build] - make lint returns an accurate status code
  [#7844](https://github.com/pulumi/pulumi/pull/7844)

- [codegen/python] - Add helper function forms `$fn_output` that
  accept `Input`s, return an `Output`, and wrap the underlying `$fn`
  call. This change addresses
  [#5758](https://github.com/pulumi/pulumi/issues/) for Python,
  making it easier to compose functions/datasources with Pulumi
  resources. [#7784](https://github.com/pulumi/pulumi/pull/7784)

- [codegen] - Add `replaceOnChange` to schema.
  [#7874](https://github.com/pulumi/pulumi/pull/7874)

- [cli/about] - Add command for debug information
  [#7817](https://github.com/pulumi/pulumi/pull/7817)

- [codegen/schema] Add a `pulumi schema check` command to validate package schemas.
  [#7865](https://github.com/pulumi/pulumi/pull/7865)

### Bug Fixes

- [sdk/python] - Fix Pulumi programs hanging when dependency graph
  forms a cycle, as when `eks.NodeGroup` declaring `eks.Cluster` as a
  parent while also depending on it indirectly via properties
  [#7887](https://github.com/pulumi/pulumi/pull/7887)

- [sdk/python] Fix a regression in Python dynamic providers introduced in #7755.

- [automation/go] Fix loading of stack settings/configs from yaml files.
  [#pulumi-kubernetes-operator/183](https://github.com/pulumi/pulumi-kubernetes-operator/issues/183)

- [codegen/python] - Fix invalid Python docstring generation for enums
  that contain doc comments with double quotes
  [#7914](https://github.com/pulumi/pulumi/pull/7914)

## 3.11.0 (2021-08-25)

### Improvements

- [auto/dotnet] - Add support for `--exact` and `--server` with `pulumi plugin install` via Automation API. BREAKING NOTE: If you are subclassing `Workspace` your `InstallPluginAsync` implementation will need to be updated to reflect the new `PluginInstallOptions` parameter.
  [#7762](https://github.com/pulumi/pulumi/pull/7796)

- [codegen/go] - Add helper function forms `$fnOutput` that accept
  `Input`s, return an `Output`, and wrap the underlying `$fn` call.
  This change addreses
  [#5758](https://github.com/pulumi/pulumi/issues/) for Go, making it
  easier to compose functions/datasources with Pulumi resources.
  [#7784](https://github.com/pulumi/pulumi/pull/7784)

- [sdk/python] - Speed up `pulumi up` on Python projects by optimizing
  `pip` invocations
  [#7819](https://github.com/pulumi/pulumi/pull/7819)

- [sdk/dotnet] - Support for calling methods.
  [#7582](https://github.com/pulumi/pulumi/pull/7582)

### Bug Fixes

- [cli] - Avoid `missing go.sum entry for module` for new Go projects.
  [#7808](https://github.com/pulumi/pulumi/pull/7808)

- [codegen/schema] - Allow hyphen in schema path reference.
  [#7824](https://github.com/pulumi/pulumi/pull/7824)

## 3.10.3 (2021-08-19)

### Improvements

- [sdk/python] - Add support for custom naming of dynamic provider resource.
  [#7633](https://github.com/pulumi/pulumi/pull/7633)

### Bug Fixes

- [codegen/go] - Fix nested collection type generation.
  [#7779](https://github.com/pulumi/pulumi/pull/7779)

- [sdk/dotnet] - Fix an exception when passing an unknown `Output` to
  the `DependsOn` resource option.
  [#7762](https://github.com/pulumi/pulumi/pull/7762)

- [engine] Include transitive children in dependency list for deletes.
  [#7788](https://github.com/pulumi/pulumi/pull/7788)

## 3.10.2 (2021-08-16)

### Improvements

- [cli] Stop printing secret value on `pulumi config set` if it looks like a secret.
  [#7327](https://github.com/pulumi/pulumi/pull/7327)

- [sdk/nodejs] Prevent Pulumi from overriding tsconfig.json options.
  [#7068](https://github.com/pulumi/pulumi/pull/7068)

- [sdk/go] - Permit declaring explicit resource dependencies via
  `ResourceInput` values.
  [#7584](https://github.com/pulumi/pulumi/pull/7584)

### Bug Fixes

- [sdk/go] - Fix marshaling behavior for undefined properties.
  [#7768](https://github.com/pulumi/pulumi/pull/7768)

- [sdk/python] - Fix program hangs when monitor becomes unavailable.
  [#7734](https://github.com/pulumi/pulumi/pull/7734)

- [sdk/python] Allow Python dynamic provider resources to be constructed outside of `__main__`.
  [#7755](https://github.com/pulumi/pulumi/pull/7755)

## 3.10.1 (2021-08-12)

### Improvements

- [sdk/go] - Depending on a component now depends on the transitive closure of its
  child resources.
  [#7732](https://github.com/pulumi/pulumi/pull/7732)

- [sdk/python] - Depending on a component now depends on the transitive closure of its
  child resources.
  [#7732](https://github.com/pulumi/pulumi/pull/7732)

## 3.10.0 (2021-08-11)

### Improvements

- [cli] - Fix the preview experience for unconfigured providers. Rather than returning the
  inputs of a resource managed by an unconfigured provider as its outputs, the engine will treat all outputs as unknown. Most
  programs will not be affected by these changes: in general, the only programs that will
  see differences are programs that:

      1. pass unknown values to provider instances
      2. use these provider instances to manage resources
      3. pass values from these resources to resources that are managed by other providers

  These kinds of programs are most common in scenarios that deploy managed Kubernetes
  clusters and Kubernetes apps within the same program, then flow values from those apps
  into other resources.

  The legacy behavior can be re-enabled by setting the `PULUMI_LEGACY_PROVIDER_PREVIEW` to
  a truthy value (e.g. `1`, `true`, etc.).

  [#7560](https://github.com/pulumi/pulumi/pull/7560)

- [automation] - Add force flag for RemoveStack in workspace
  [#7523](https://github.com/pulumi/pulumi/pull/7523)

### Bug Fixes

- [cli] - Properly parse Git remotes with periods or hyphens.
  [#7386](https://github.com/pulumi/pulumi/pull/7386)

- [codegen/python] - Recover good IDE completion experience over
  module imports that was compromised when introducing the lazy import
  optimization.
  [#7487](https://github.com/pulumi/pulumi/pull/7487)

- [sdk/python] - Use `Sequence[T]` instead of `List[T]` for several `Resource`
  parameters.
  [#7698](https://github.com/pulumi/pulumi/pull/7698)

- [auto/nodejs] - Fix a case where inline programs could exit with outstanding async work.
  [#7704](https://github.com/pulumi/pulumi/pull/7704)

- [sdk/nodejs] - Use ESlint instead of TSlint
  [#7719](https://github.com/pulumi/pulumi/pull/7719)

- [sdk/python] - Fix pulumi.property's default value handling.
  [#7736](https://github.com/pulumi/pulumi/pull/7736)

## 3.9.1 (2021-07-29)

### Bug Fixes

- [cli] - Respect provider aliases
  [#7166](https://github.com/pulumi/pulumi/pull/7166)

- [cli] - `pulumi stack ls` now returns all accessible stacks (removing
  earlier cap imposed by the httpstate backend).
  [#3620](https://github.com/pulumi/pulumi/issues/3620)

- [sdk/go] - Fix panics caused by logging from `ApplyT`, affecting
  `pulumi-docker` and potentially other providers
  [#7661](https://github.com/pulumi/pulumi/pull/7661)

- [sdk/python] - Handle unknown results from methods.
  [#7677](https://github.com/pulumi/pulumi/pull/7677)

## 3.9.0 (2021-07-28)

### Improvements

- [sdk/go] - Add stack output helpers for numeric types.
  [#7410](https://github.com/pulumi/pulumi/pull/7410)

- [sdk/python] - Permit `Input[Resource]` values in `depends_on`.
  [#7559](https://github.com/pulumi/pulumi/pull/7559)

- [backend/filestate] - Allow pulumi stack ls to see all stacks regardless of passphrase.
  [#7660](https://github.com/pulumi/pulumi/pull/7660)

### Bug Fixes

- [sdk/{go,python,nodejs}] - Rehydrate provider resources in `Construct`.
  [#7624](https://github.com/pulumi/pulumi/pull/7624)

- [engine] - Include children when targeting components.
  [#7605](https://github.com/pulumi/pulumi/pull/7605)

- [cli] - Restore passing log options to providers when `--logflow` is specified
  https://github.com/pulumi/pulumi/pull/7640

- [sdk/nodejs] - Fix `pulumi up --logflow` causing Node multi-lang components to hang
  [#7644](https://github.com/pulumi/pulumi/pull/)

- [sdk/{dotnet,python,nodejs}] - Set the package on DependencyProviderResource.
  [#7630](https://github.com/pulumi/pulumi/pull/7630)

## 3.8.0 (2021-07-22)

### Improvements

- [sdk/dotnet] - Fix async await warnings.
  [#7537](https://github.com/pulumi/pulumi/pull/7537)

- [codegen/dotnet] - Emit dynamic config-getters.
  [#7549](https://github.com/pulumi/pulumi/pull/7549)

- [sdk/python] - Support for authoring resource methods in Python.
  [#7555](https://github.com/pulumi/pulumi/pull/7555)

- [sdk/{go,dotnet}] - Admit non-asset/archive values when unmarshalling into assets and archives.
  [#7579](https://github.com/pulumi/pulumi/pull/7579)

### Bug Fixes

- [sdk/dotnet] - Fix for race conditions in .NET SDK that used to
  manifest as a `KeyNotFoundException` from `WhileRunningAsync`.
  [#7529](https://github.com/pulumi/pulumi/pull/7529)

- [sdk/go] - Fix target and replace options for the Automation API.
  [#7426](https://github.com/pulumi/pulumi/pull/7426)

- [cli] - Don't escape special characters when printing JSON.
  [#7593](https://github.com/pulumi/pulumi/pull/7593)

- [sdk/go] - Fix panic when marshaling `self` in a method.
  [#7604](https://github.com/pulumi/pulumi/pull/7604)

## 3.7.1 (2021-07-19)

### Improvements

- [codegen/python,nodejs] Emit dynamic config-getters.
  [#7447](https://github.com/pulumi/pulumi/pull/7447), [#7530](https://github.com/pulumi/pulumi/pull/7530)

- [sdk/python] Make `Output[T]` covariant
  [#7483](https://github.com/pulumi/pulumi/pull/7483)

### Bug Fixes

- [sdk/nodejs] Fix a bug in closure serialization.
  [#6999](https://github.com/pulumi/pulumi/pull/6999)

- [cli] Normalize cloud URL during login
  [#7544](https://github.com/pulumi/pulumi/pull/7544)

- [sdk/nodejs,dotnet] Wait on remote component dependencies
  [#7541](https://github.com/pulumi/pulumi/pull/7541)

## 3.7.0 (2021-07-13)

### Improvements

- [sdk/nodejs] Support for calling resource methods.
  [#7377](https://github.com/pulumi/pulumi/pull/7377)

- [sdk/go] Support for calling resource methods.
  [#7437](https://github.com/pulumi/pulumi/pull/7437)

### Bug Fixes

- [codegen/go] Reimplement strict go enums to be Inputs.
  [#7383](https://github.com/pulumi/pulumi/pull/7383)

- [codegen/go] Emit To[ElementType]Output methods for go enum output types.
  [#7499](https://github.com/pulumi/pulumi/pull/7499)

## 3.6.1 (2021-07-07)

### Improvements

- [sdk] Add `replaceOnChanges` resource option.
  [#7226](https://github.com/pulumi/pulumi/pull/7226)

- [sdk/go] Support for authoring resource methods in Go.
  [#7379](https://github.com/pulumi/pulumi/pull/7379)

### Bug Fixes

- [sdk/python] Fix an issue where dependency keys were incorrectly translates to camelcase.
  [#7443](https://github.com/pulumi/pulumi/pull/7443)

- [cli] Fix rendering of diffs for resource without DetailedDiffs.
  [#7500](https://github.com/pulumi/pulumi/pull/7500)

## 3.6.0 (2021-06-30)

### Improvements

- [cli] Added support for passing custom paths that need
  to be watched by the `pulumi watch` command.
  [#7115](https://github.com/pulumi/pulumi/pull/7247)

- [auto/nodejs] Fail early when multiple versions of `@pulumi/pulumi` are detected in nodejs inline programs.
  [#7349](https://github.com/pulumi/pulumi/pull/7349)

- [sdk/go] Add preliminary support for unmarshaling plain arrays and maps of output values.
  [#7369](https://github.com/pulumi/pulumi/pull/7369)

- Initial support for resource methods (Node.js authoring, Python calling).
  [#7363](https://github.com/pulumi/pulumi/pull/7363)

### Bug Fixes

- [sdk/dotnet] Fix swallowed nested exceptions with inline program, so they correctly bubble to the consumer.
  [#7323](https://github.com/pulumi/pulumi/pull/7323)

- [sdk/go] Specify known when creating outputs for `construct`.
  [#7343](https://github.com/pulumi/pulumi/pull/7343)

- [cli] Fix passphrase rotation.
  [#7347](https://github.com/pulumi/pulumi/pull/7347)

- [multilang/python] Fix nested module generation.
  [#7353](https://github.com/pulumi/pulumi/pull/7353)

- [multilang/nodejs] Fix a hang when an error is thrown within an apply in a remote component.
  [#7365](https://github.com/pulumi/pulumi/pull/7365)

- [codegen/python] Include enum docstrings for python.
  [#7374](https://github.com/pulumi/pulumi/pull/7374)

## 3.5.1 (2021-06-16)

**Please Note:** The v3.5.0 release did not complete and was re-released at the same commit as v3.5.1.

### Improvements

- [dotnet/sdk] Support microsoft logging extensions with inline programs.
  [#7117](https://github.com/pulumi/pulumi/pull/7117)

- [dotnet/sdk] Add create unknown to output utilities.
  [#7173](https://github.com/pulumi/pulumi/pull/7173)

- [dotnet] Fix Resharper code issues.
  [#7178](https://github.com/pulumi/pulumi/pull/7178)

- [codegen] Include properties with an underlying type of string on Go provider instances.
  [#7230](https://github.com/pulumi/pulumi/pull/7230)

- [cli] Provide a more helpful error instead of panicking when codegen fails during import.
  [#7265](https://github.com/pulumi/pulumi/pull/7265)

- [codegen/python] Cache package version for improved performance.
  [#7293](https://github.com/pulumi/pulumi/pull/7293)

- [sdk/python] Reduce `log.debug` calls for improved performance.
  [#7295](https://github.com/pulumi/pulumi/pull/7295)

### Bug Fixes

- [sdk/dotnet] Fix resources destroyed after exception thrown during inline program.
  [#7299](https://github.com/pulumi/pulumi/pull/7299)

- [sdk/python] Fix regression in behaviour for `Output.from_input({})`.
  [#7254](https://github.com/pulumi/pulumi/pull/7254)

- [sdk/python] Prevent infinite loops when iterating `Output` objects.
  [#7288](https://github.com/pulumi/pulumi/pull/7288)

- [codegen/python] Rename conflicting ResourceArgs classes.
  [#7171](https://github.com/pulumi/pulumi/pull/7171)

## 3.4.0 (2021-06-05)

### Improvements

- [dotnet/sdk] Add get value async to output utilities.
  [#7170](https://github.com/pulumi/pulumi/pull/7170)

### Bug Fixes

- [CLI] Fix broken venv for Python projects started from templates.
  [#6624](https://github.com/pulumi/pulumi/pull/6623)

- [cli] Send plugin install output to stderr, so that it doesn't
  clutter up --json, automation API scenarios, and so on.
  [#7115](https://github.com/pulumi/pulumi/pull/7115)

- [cli] Protect against panics when using the wrong resource type with `pulumi import`.
  [#7202](https://github.com/pulumi/pulumi/pull/7202)

- [auto/nodejs] Emit warning instead of breaking on parsing JSON events for automation API.
  [#7162](https://github.com/pulumi/pulumi/pull/7162)

- [sdk/python] Improve performance of `Output.from_input` and `Output.all` on nested objects.
  [#7175](https://github.com/pulumi/pulumi/pull/7175)

### Misc
- [cli] Update version of go-cloud used by Pulumi to `0.23.0`.
  [#7204](https://github.com/pulumi/pulumi/pull/7204)

## 3.3.1 (2021-05-25)

### Improvements

- [dotnet/sdk] Use source context with serilog.
  [#7095](https://github.com/pulumi/pulumi/pull/7095)

- [auto/dotnet] Make StackDeployment.FromJsonString public.
  [#7067](https://github.com/pulumi/pulumi/pull/7067)

- [sdk/python] Generated SDKs may now be installed from in-tree source.
  [#7097](https://github.com/pulumi/pulumi/pull/7097)

### Bug Fixes

- [auto/nodejs] Fix an intermittent bug in parsing JSON events.
  [#7032](https://github.com/pulumi/pulumi/pull/7032)

- [auto/dotnet] Fix deserialization of CancelEvent in .NET 5.
  [#7051](https://github.com/pulumi/pulumi/pull/7051)

- Temporarily disable warning when a secret config is read as a non-secret.
  [#7129](https://github.com/pulumi/pulumi/pull/7129)

## 3.3.0 (2021-05-20)

### Improvements

- [cli] Provide user information when protected resources are not able to be deleted
  [#7055](https://github.com/pulumi/pulumi/pull/7055)

- [cli] Error instead of panic on invalid state file import
  [#7065](https://github.com/pulumi/pulumi/pull/7065)

- Warn when a secret config is read as a non-secret
  [#6896](https://github.com/pulumi/pulumi/pull/6896)
  [#7078](https://github.com/pulumi/pulumi/pull/7078)
  [#7079](https://github.com/pulumi/pulumi/pull/7079)
  [#7080](https://github.com/pulumi/pulumi/pull/7080)

- [sdk/nodejs|python] Add GetSchema support to providers
  [#6892](https://github.com/pulumi/pulumi/pull/6892)

- [auto/dotnet] Provide PulumiFn implementation that allows runtime stack type
  [#6910](https://github.com/pulumi/pulumi/pull/6910)

- [auto/go] Provide GetPermalink for all results
  [#6875](https://github.com/pulumi/pulumi/pull/6875)

### Bug Fixes

- [sdk/python] Fix relative `runtime:options:virtualenv` path resolution to ignore `main` project attribute
  [#6966](https://github.com/pulumi/pulumi/pull/6966)

- [auto/dotnet] Disable Language Server Host logging and checking appsettings.json config
  [#7023](https://github.com/pulumi/pulumi/pull/7023)

- [auto/python] Export missing `ProjectBackend` type
  [#6984](https://github.com/pulumi/pulumi/pull/6984)

- [sdk/nodejs] Fix noisy errors.
  [#6995](https://github.com/pulumi/pulumi/pull/6995)

- Config: Avoid emitting integers in objects using exponential notation.
  [#7005](https://github.com/pulumi/pulumi/pull/7005)

- [codegen/python] Fix issue with lazy_import affecting pulumi-eks
  [#7024](https://github.com/pulumi/pulumi/pull/7024)

- Ensure that all outstanding asynchronous work is awaited before returning from a .NET
  Pulumi program.
  [#6993](https://github.com/pulumi/pulumi/pull/6993)

- Config: Avoid emitting integers in objects using exponential notation.
  [#7005](https://github.com/pulumi/pulumi/pull/7005)

- Build: Add vs code dev container
  [#7052](https://github.com/pulumi/pulumi/pull/7052)

- Ensure that all outstanding asynchronous work is awaited before returning from a Go
  Pulumi program. Note that this may require changes to programs that use the
  `pulumi.NewOutput` API.
  [#6983](https://github.com/pulumi/pulumi/pull/6983)

## 3.2.1 (2021-05-06)

### Bug Fixes

- [cli] Fix a regression caused by [#6893](https://github.com/pulumi/pulumi/pull/6893) that stopped stacks created
  with empty passphrases from completing successful pulumi commands when loading the passphrase secrets provider.
  [#6976](https://github.com/pulumi/pulumi/pull/6976)

## 3.2.0 (2021-05-05)

### Enhancements

- [auto/go] Provide GetPermalink for all results
  [#6875](https://github.com/pulumi/pulumi/pull/6875)

- [automation/*] Add support for getting stack outputs using Workspace
  [#6859](https://github.com/pulumi/pulumi/pull/6859)

- [automation/*] Optionally skip Automation API version check
  [#6882](https://github.com/pulumi/pulumi/pull/6882)
  The version check can be skipped by passing a non-empty value to the `PULUMI_AUTOMATION_API_SKIP_VERSION_CHECK` environment variable.

- [auto/go,nodejs] Add UserAgent to update/pre/refresh/destroy options.
  [#6935](https://github.com/pulumi/pulumi/pull/6935)

### Bug Fixes

- [cli] Return an appropriate error when a user has not set `PULUMI_CONFIG_PASSPHRASE` nor `PULUMI_CONFIG_PASSPHRASE_FILE`
  when trying to access the Passphrase Secrets Manager
  [#6893](https://github.com/pulumi/pulumi/pull/6893)

- [cli] Prevent against panic when using a ResourceReference as a program output
  [#6962](https://github.com/pulumi/pulumi/pull/6962)

- [sdk/python] Fix bug in MockResourceArgs.
  [#6863](https://github.com/pulumi/pulumi/pull/6863)

- [sdk/python] Address issues when using resource subclasses.
  [#6890](https://github.com/pulumi/pulumi/pull/6890)

- [sdk/python] Fix type-related regression on Python 3.6.
  [#6942](https://github.com/pulumi/pulumi/pull/6942)

- [sdk/python] Don't error when a dict input value has a mismatched type annotation.
  [#6949](https://github.com/pulumi/pulumi/pull/6949)

- [automation/dotnet] Fix EventLogWatcher failing to read events after an exception was thrown
  [#6821](https://github.com/pulumi/pulumi/pull/6821)

- [automation/dotnet] Use stackName in ImportStack
  [#6858](https://github.com/pulumi/pulumi/pull/6858)

- [automation/go] Improve autoError message formatting
  [#6924](https://github.com/pulumi/pulumi/pull/6924)

### Misc.

- [auto/dotnet] Bump YamlDotNet to 11.1.1
  [#6915](https://github.com/pulumi/pulumi/pull/6915)

- [sdk/dotnet] Enable deterministic builds
  [#6917](https://github.com/pulumi/pulumi/pull/6917)

- [auto/*] Bump minimum version to v3.1.0.
  [#6852](https://github.com/pulumi/pulumi/pull/6852)

## 3.1.0 (2021-04-22)

### Breaking Changes

Please note, the following 2 breaking changes were included in our [3.0 changlog](https://www.pulumi.com/docs/get-started/install/migrating-3.0/#updated-cli-behavior-in-pulumi-30)
Unfortunately, the initial release did not include that change. We apologize for any confusion or inconvenience this may have included the addressed behaviour.

- [cli] Standardize stack select behavior to ensure that passing `--stack` does not make that the current stack.
  [#6840](https://github.com/pulumi/pulumi/pull/6840)

- [cli] Set pagination defaults for `pulumi stack history` to 10 entries.
  [#6841](https://github.com/pulumi/pulumi/pull/6841)

### Enhancements

- [sdk/nodejs] Handle providers for RegisterResourceRequest
  [#6795](https://github.com/pulumi/pulumi/pull/6795)

- [automation/dotnet] Remove dependency on Gprc.Tools for F# / Paket compatibility
  [#6793](https://github.com/pulumi/pulumi/pull/6793)

### Bug Fixes

- [codegen] Fix codegen for types that are used by both resources and functions.
  [#6811](https://github.com/pulumi/pulumi/pull/6811)

- [sdk/python] Fix bug in `get_resource_module` affecting resource hydration.
  [#6833](https://github.com/pulumi/pulumi/pull/6833)

- [automation/python] Fix bug in UpdateSummary deserialization for nested config values.
  [#6838](https://github.com/pulumi/pulumi/pull/6838)

## 3.0.0 (2021-04-19)

### Breaking Changes

- [sdk/cli] Bump version of Pulumi CLI and SDK to v3
  [#6554](https://github.com/pulumi/pulumi/pull/6554)

- Dropped support for NodeJS < v11.x

- [CLI] Standardize the `--stack` flag to *not* set the stack as current (i.e. setStack=false) across CLI commands.
  [#6300](https://github.com/pulumi/pulumi/pull/6300)

- [CLI] Set pagination defaults for `pulumi stack history` to 10 entries.
  [#6739](https://github.com/pulumi/pulumi/pull/6739)

- [CLI] Remove `pulumi history` command. This was previously deprecated and replaced by `pulumi stack history`
  [#6724](https://github.com/pulumi/pulumi/pull/6724)

- [sdk/*] Refactor Mocks newResource and call to accept an argument struct for future extensibility rather than individual args
  [#6672](https://github.com/pulumi/pulumi/pull/6672)

- [sdk/nodejs] Enable nodejs dynamic provider caching by default on program side.
  [#6704](https://github.com/pulumi/pulumi/pull/6704)

- [sdk/python] Improved dict key translation support (3.0-based providers will opt-in to the improved behavior)
  [#6695](https://github.com/pulumi/pulumi/pull/6695)

- [sdk/python] Allow using Python to build resource providers for multi-lang components.
  [#6715](https://github.com/pulumi/pulumi/pull/6715)

- [sdk/go] Simplify `Apply` method options to reduce binary size
  [#6607](https://github.com/pulumi/pulumi/pull/6607)

- [Automation/*] All operations use `--stack` to specify the stack instead of running `select stack` before the operation.
  [#6300](https://github.com/pulumi/pulumi/pull/6300)

- [Automation/go] Moving go automation API package from sdk/v2/go/x/auto -> sdk/v2/go/auto
  [#6518](https://github.com/pulumi/pulumi/pull/6518)

- [Automation/nodejs] Moving NodeJS automation API package from sdk/nodejs/x/automation -> sdk/nodejs/automation
  [#6518](https://github.com/pulumi/pulumi/pull/6518)

- [Automation/python] Moving Python automation API package from pulumi.x.automation -> pulumi.automation
  [#6518](https://github.com/pulumi/pulumi/pull/6518)

- [Automation/go] Moving go automation API package from sdk/v2/go/x/auto -> sdk/v2/go/auto
  [#6518](https://github.com/pulumi/pulumi/pull/6518)


### Enhancements

- [sdk/nodejs] Add support for multiple V8 VM contexts in closure serialization.
  [#6648](https://github.com/pulumi/pulumi/pull/6648)

- [sdk] Handle providers for RegisterResourceRequest
  [#6771](https://github.com/pulumi/pulumi/pull/6771)
  [#6781](https://github.com/pulumi/pulumi/pull/6781)
  [#6786](https://github.com/pulumi/pulumi/pull/6786)

- [sdk/go] Support defining remote components in Go.
  [#6403](https://github.com/pulumi/pulumi/pull/6403)


### Bug Fixes

- [CLI] Clean the template cache if the repo remote has changed.
  [#6784](https://github.com/pulumi/pulumi/pull/6784)

## 2.25.2 (2021-04-17)

### Bug Fixes

- [cli] Fix a bug that prevented copying checkpoint files when using Azure Blob Storage
  as the backend provider. [#6794](https://github.com/pulumi/pulumi/pull/6794)

## 2.25.1 (2021-04-15)

### Bug Fixes

- [automation/python] Fix serialization bug in `StackSettings`
  [#6776](https://github.com/pulumi/pulumi/pull/6776)

## 2.25.0 (2021-04-14)

### Breaking

- [automation/dotnet] Rename (Get,Set,Remove)Config(Value)
  [#6731](https://github.com/pulumi/pulumi/pull/6731)

  The following methods on Workspace and WorkspaceStack classes have
  been renamed. Please update your code (before -> after):

  * GetConfigValue -> GetConfig
  * SetConfigValue -> SetConfig
  * RemoveConfigValue -> RemoveConfig
  * GetConfig -> GetAllConfig
  * SetConfig -> SetAllConfig
  * RemoveConfig -> RemoveAllConfig

  This change was made to align with the other Pulumi language SDKs.

### Improvements

- [cli] Add option to print absolute rather than relative dates in stack history
  [#6742](https://github.com/pulumi/pulumi/pull/6742)

  Example:
  ```bash
  pulumi stack history --full-dates
  ```

- [cli] Enable absolute and relative parent paths for pulumi main
  [#6734](https://github.com/pulumi/pulumi/pull/6734)

- [sdk/dotnet] Thread-safe concurrency-friendly global state
  [#6139](https://github.com/pulumi/pulumi/pull/6139)

- [tooling] Update pulumi python docker image to python 3.9
  [#6706](https://github.com/pulumi/pulumi/pull/6706)

- [sdk/nodejs] Add program side caching for dynamic provider serialization behind env var
  [#6673](https://github.com/pulumi/pulumi/pull/6673)

- [sdk/nodejs] Allow prompt values in `construct` for multi-lang components.
  [#6522](https://github.com/pulumi/pulumi/pull/6522)

- [automation/dotnet] Allow null environment variables
  [#6687](https://github.com/pulumi/pulumi/pull/6687)

- [automation/dotnet] Expose WorkspaceStack.GetOutputsAsync
  [#6699](https://github.com/pulumi/pulumi/pull/6699)

  Example:
  ```csharp
  var stack = await WorkspaceStack.CreateAsync(stackName, workspace);
  await stack.SetConfigAsync(config);
  var initialOutputs = await stack.GetOutputsAsync();
  ```

- [automation/dotnet] Implement (Import,Export)StackAsync methods on LocalWorkspace and WorkspaceStack and expose StackDeployment helper class.
  [#6728](https://github.com/pulumi/pulumi/pull/6728)

  Example:
  ```csharp
  var stack = await WorkspaceStack.CreateAsync(stackName, workspace);
  var upResult = await stack.UpAsync();
  deployment = await workspace.ExportStackAsync(stackName);
  ```

- [automation/dotnet] Implement CancelAsync method on WorkspaceStack
  [#6729](https://github.com/pulumi/pulumi/pull/6729)

  Example:
  ```csharp
  var stack = await WorkspaceStack.CreateAsync(stackName, workspace);
  var cancelTask = stack.CancelAsync();
  ```

- [automation/python] Expose structured logging for Stack.up/preview/refresh/destroy.
  [#6527](https://github.com/pulumi/pulumi/pull/6527)

  You can now pass in an `on_event` callback function as a keyword arg to `up`, `preview`, `refresh`
  and `destroy` to process streaming json events defined in `automation/events.py`

  Example:
  ```python
  stack.up(on_event=print)
  ```

### Bug Fixes

- [sdk/go] Fix wrongly named Go modules
  [#6775](https://github.com/pulumi/pulumi/issues/6775)

- [cli] Handle non-existent creds file in `pulumi logout --all`
  [#6741](https://github.com/pulumi/pulumi/pull/6741)

- [automation/nodejs] Do not run the promise leak checker if an inline program has errored.
  [#6758](https://github.com/pulumi/pulumi/pull/6758)

- [sdk/nodejs] Explicitly create event log file for NodeJS Automation API.
  [#6730](https://github.com/pulumi/pulumi/pull/6730)

- [sdk/nodejs] Fix error handling for failed logging statements
  [#6714](https://github.com/pulumi/pulumi/pull/6714)

- [sdk/nodejs] Fix `Construct` to wait for child resources of a multi-lang components to be created.
  [#6452](https://github.com/pulumi/pulumi/pull/6452)

- [sdk/python] Fix serialization bug if output contains 'items' property.
  [#6701](https://github.com/pulumi/pulumi/pull/6701)

- [automation] Set default value for 'main' for inline programs to support relative paths, assets, and closure serialization.
  [#6743](https://github.com/pulumi/pulumi/pull/6743)

- [automation/dotnet] Environment variable value type is now nullable.
  [#6520](https://github.com/pulumi/pulumi/pull/6520)

- [automation/dotnet] Fix GetConfigValueAsync failing to deserialize
  [#6698](https://github.com/pulumi/pulumi/pull/6698)

- [automation] Fix (de)serialization of StackSettings in .NET, Node, and Python.
  [#6752](https://github.com/pulumi/pulumi/pull/6752)
  [#6754](https://github.com/pulumi/pulumi/pull/6754)
  [#6749](https://github.com/pulumi/pulumi/pull/6749)

## 2.24.1 (2021-04-01)

### Bug Fixes

- [cli] Revert the swapping out of the YAML parser library
  [#6681](https://github.com/pulumi/pulumi/pull/6681)

- [automation/go,python,nodejs] Respect pre-existing Pulumi.yaml for inline programs.
  [#6655](https://github.com/pulumi/pulumi/pull/6655)

## 2.24.0 (2021-03-31)

### Improvements

- [sdk/nodejs] Add provider side caching for dynamic provider deserialization
  [#6657](https://github.com/pulumi/pulumi/pull/6657)

- [automation/dotnet] Expose structured logging
  [#6572](https://github.com/pulumi/pulumi/pull/6572)

- [cli] Support full fidelity YAML round-tripping
  - Strip Byte-order Mark (BOM) from YAML configs during load. [#6636](https://github.com/pulumi/pulumi/pull/6636)
  - Swap out YAML parser library [#6642](https://github.com/pulumi/pulumi/pull/6642)

- [sdk/python] Ensure all async tasks are awaited prior to exit.
  [#6606](https://github.com/pulumi/pulumi/pull/6606)

### Bug Fixes

- [sdk/nodejs] Fix error propagation in registerResource and other resource methods.
  [#6644](https://github.com/pulumi/pulumi/pull/6644)

- [automation/python] Fix passing of additional environment variables.
  [#6639](https://github.com/pulumi/pulumi/pull/6639)

- [sdk/python] Make exceptions raised by calls to provider functions (e.g. data sources) catchable.
  [#6504](https://github.com/pulumi/pulumi/pull/6504)

- [automation/go,python,nodejs] Respect pre-existing Pulumi.yaml for inline programs.
  [#6655](https://github.com/pulumi/pulumi/pull/6655)

## 2.23.2 (2021-03-25)

### Improvements

- [cli] Improve diff displays during `pulumi refresh`
  [#6568](https://github.com/pulumi/pulumi/pull/6568)

- [sdk/go] Cache loaded configuration files.
  [#6576](https://github.com/pulumi/pulumi/pull/6576)

- [sdk/nodejs] Allow `Mocks::newResource` to determine whether the created resource is a `CustomResource`.
  [#6551](https://github.com/pulumi/pulumi/pull/6551)

- [automation/*] Implement minimum version checking and add:
  - Go: `LocalWorkspace.PulumiVersion()` [#6577](https://github.com/pulumi/pulumi/pull/6577)
  - Nodejs: `LocalWorkspace.pulumiVersion` [#6580](https://github.com/pulumi/pulumi/pull/6580)
  - Python: `LocalWorkspace.pulumi_version` [#6589](https://github.com/pulumi/pulumi/pull/6589)
  - Dotnet: `LocalWorkspace.PulumiVersion` [#6590](https://github.com/pulumi/pulumi/pull/6590)

### Bug Fixes

- [sdk/python] Fix automatic venv creation
  [#6599](https://github.com/pulumi/pulumi/pull/6599)

- [automation/python] Fix Settings file save
  [#6605](https://github.com/pulumi/pulumi/pull/6605)

- [sdk/dotnet] Remove MaybeNull from Output/Input.Create to avoid spurious warnings
  [#6600](https://github.com/pulumi/pulumi/pull/6600)

## 2.23.1 (2021-03-17)

### Bug Fixes

- [cli] Fix a bug where a version wasn't passed to go install commands as part of `make brew` installs from homebrew
  [#6566](https://github.com/pulumi/pulumi/pull/6566)

## 2.23.0 (2021-03-17)

### Breaking

- [automation/go] Expose structured logging for Stack.Up/Preview/Refresh/Destroy.
  [#6436](https://github.com/pulumi/pulumi/pull/6436)

This change is marked breaking because it changes the shape of the `PreviewResult` struct.

**Before**

```go
type PreviewResult struct {
  Steps         []PreviewStep  `json:"steps"`
  ChangeSummary map[string]int `json:"changeSummary"`
}
```

**After**

```go
type PreviewResult struct {
  StdOut        string
  StdErr        string
  ChangeSummary map[apitype.OpType]int
}
```

- [automation/dotnet] Add ability to capture stderr
  [#6513](https://github.com/pulumi/pulumi/pull/6513)

This change is marked breaking because it also renames `OnOutput` to `OnStandardOutput`.

### Improvements

- [sdk/go] Add helpers to convert raw Go maps and arrays to Pulumi `Map` and `Array` inputs.
  [#6337](https://github.com/pulumi/pulumi/pull/6337)

- [sdk/go] Return zero values instead of panicing in `Index` and `Elem` methods.
  [#6338](https://github.com/pulumi/pulumi/pull/6338)

- [sdk/go] Support multiple folders in GOPATH.
  [#6228](https://github.com/pulumi/pulumi/pull/6228

- [cli] Add ability to download arm64 provider plugins
  [#6492](https://github.com/pulumi/pulumi/pull/6492)

- [build] Updating Pulumi to use Go 1.16
  [#6470](https://github.com/pulumi/pulumi/pull/6470)

- [build] Adding a Pulumi arm64 binary for use on new macOS hardware.
  Please note that `pulumi watch` will not be supported on darwin/arm64 builds.
  [#6492](https://github.com/pulumi/pulumi/pull/6492)

- [automation/nodejs] Expose structured logging for Stack.up/preview/refresh/destroy.
  [#6454](https://github.com/pulumi/pulumi/pull/6454)

- [automation/nodejs] Add `onOutput` event handler to `PreviewOptions`.
  [#6507](https://github.com/pulumi/pulumi/pull/6507)

- [cli] Add locking support to the self-managed backends using the `PULUMI_SELF_MANAGED_STATE_LOCKING=1` environment variable.
  [#2697](https://github.com/pulumi/pulumi/pull/2697)

### Bug Fixes

- [sdk/python] Fix mocks issue when passing a resource more than once.
  [#6479](https://github.com/pulumi/pulumi/pull/6479)

- [automation/dotnet] Add ReadDiscard OperationType
  [#6493](https://github.com/pulumi/pulumi/pull/6493)

- [cli] Ensure the user has the correct access to the secrets manager before using it as part of
  `pulumi stack export --show-secrets`.
  [#6215](https://github.com/pulumi/pulumi/pull/6210)

- [sdk/go] Implement getResource in the mock monitor.
  [#5923](https://github.com/pulumi/pulumi/pull/5923)

## 2.22.0 (2021-03-03)

### Improvements

- [#6410](https://github.com/pulumi/pulumi/pull/6410) Add `diff` option to Automation API's `preview` and `up`

### Bug Fixes

- [automation/dotnet] resolve issue with OnOutput delegate not being called properly during pulumi process execution.
  [#6435](https://github.com/pulumi/pulumi/pull/6435)

- [automation/python,nodejs,dotnet] BREAKING Remove `summary` property from `PreviewResult`.
  The `summary` property on `PreviewResult` returns a result that is always incorrect and is being removed.
  [#6405](https://github.com/pulumi/pulumi/pull/6405)

- [automation/python] Fix Windows error caused by use of NamedTemporaryFile in automation api.
  [#6421](https://github.com/pulumi/pulumi/pull/6421)

- [sdk/nodejs] Serialize default parameters correctly. [#6397](https://github.com/pulumi/pulumi/pull/6397)

- [cli] Respect provider aliases while diffing resources.
  [#6453](https://github.com/pulumi/pulumi/pull/6453)

## 2.21.2 (2021-02-22)

### Improvements

- [cli] Disable permalinks to the update details page when using self-managed backends (S3, Azure, GCS). Should the user
  want to get permalinks when using a self backend, they can pass a flag:
      `pulumi up --suppress-permalink false`.
  Permalinks for these self-managed backends will be suppressed on `update`, `preview`, `destroy`, `import` and `refresh`
  operations.
  [#6251](https://github.com/pulumi/pulumi/pull/6251)

- [cli] Added commands `config set-all` and `config rm-all` to set and remove multiple configuration keys.
  [#6373](https://github.com/pulumi/pulumi/pull/6373)

- [automation/*] Consume `config set-all` and `config rm-all` from automation API.
  [#6388](https://github.com/pulumi/pulumi/pull/6388)

- [sdk/dotnet] C# Automation API.
  [#5761](https://github.com/pulumi/pulumi/pull/5761)

- [sdk/dotnet] F# API to specify stack options.
  [#5077](https://github.com/pulumi/pulumi/pull/5077)

### Bug Fixes

- [sdk/nodejs] Don't error when loading multiple copies of the same version of a Node.js
  component package. [#6387](https://github.com/pulumi/pulumi/pull/6387)

- [cli] Skip unnecessary state file writes to address performance regression introduced in 2.16.2.
  [#6396](https://github.com/pulumi/pulumi/pull/6396)

## 2.21.1 (2021-02-18)

### Bug Fixes

- [sdk/python] Fixed a change to `Output.all()` that raised an error if no inputs are passed in.
  [#6381](https://github.com/pulumi/pulumi/pull/6381)

## 2.21.0 (2021-02-17)

### Improvements

- [cli] Added pagination options to `pulumi stack history` [#6292](https://github.com/pulumi/pulumi/pull/6292)
  This is used as follows:
  `pulumi stack history --page-size=20 --page=1`

- [automation/*] Added pagination options for stack history in Automation API SDKs to improve
  performance of stack updates. [#6257](https://github.com/pulumi/pulumi/pull/6257)
  This is used similar to the following example in go:
```go
  func ExampleStack_History() {
	ctx := context.Background()
	stackName := FullyQualifiedStackName("org", "project", "stack")
	stack, _ := SelectStackLocalSource(ctx, stackName, filepath.Join(".", "program"))
	pageSize := 0
	page := 0
	hist, _ := stack.History(ctx, pageSize, page)
	fmt.Println(hist[0].StartTime)
  }
```

- [pkg/testing/integration] Changed the default behavior for Python test projects to use `UseAutomaticVirtualEnv` by
  default. `UsePipenv` is now the way to use pipenv with tests.
  [#6318](https://github.com/pulumi/pulumi/pull/6318)

### Bug Fixes

- [automation/go] Exposed the version in the UpdateSummary for use in understanding the version of a stack update
  [#6339](https://github.com/pulumi/pulumi/pull/6339)

- [cli] Changed the behavior for Python on Windows to look for `python` binary first instead of `python3`.
  [#6317](https://github.com/pulumi/pulumi/pull/6317)

- [sdk/python] Gracefully handle monitor shutdown in the python runtime without exiting the process.
  [#6249](https://github.com/pulumi/pulumi/pull/6249)

- [sdk/python] Fixed a bug in `contains_unknowns` where outputs with a property named "values" failed with a TypeError.
  [#6264](https://github.com/pulumi/pulumi/pull/6264)

- [sdk/python] Allowed keyword args in Output.all() to create a dict.
  [#6269](https://github.com/pulumi/pulumi/pull/6269)

- [sdk/python] Defined `__all__` in modules for better IDE autocomplete.
  [#6351](https://github.com/pulumi/pulumi/pull/6351)

- [automation/python] Fixed a bug in nested configuration parsing.
  [#6349](https://github.com/pulumi/pulumi/pull/6349)

## 2.20.0 (2021-02-03)

- [sdk/python] Fix `Output.from_input` to unwrap nested output values in input types (args classes), which addresses
  an issue that was preventing passing instances of args classes with nested output values to Provider resources.
  [#6221](https://github.com/pulumi/pulumi/pull/6221)

## 2.19.0 (2021-01-27)

- [sdk/nodejs] Always read and write NodeJS runtime options from the environment.
  [#6076](https://github.com/pulumi/pulumi/pull/6076)

- [sdk/go] Take a breaking change to remove unidiomatic numerical types and drastically improve build performance (binary size and compilation time).
  [#6143](https://github.com/pulumi/pulumi/pull/6143)

- [cli] Ensure `pulumi stack change-secrets-provider` allows rotating the key from hashivault to passphrase provider
  [#6210](https://github.com/pulumi/pulumi/pull/6210)

## 2.18.2 (2021-01-22)

- [CLI] Fix malformed resource value bug.
  [#6164](https://github.com/pulumi/pulumi/pull/6164)

- [sdk/dotnet] Fix `RegisterResourceOutputs` to serialize resources as resource references
  only when the monitor reports that resource references are supported.
  [#6172](https://github.com/pulumi/pulumi/pull/6172)

- [CLI] Avoid panic for diffs with invalid property paths.
  [#6159](https://github.com/pulumi/pulumi/pull/6159)

- Enable resource reference feature by default.
  [#6202](https://github.com/pulumi/pulumi/pull/6202)

## 2.18.1 (2021-01-21)

- Revert [#6125](https://github.com/pulumi/pulumi/pull/6125) as it caused a which introduced a bug with serializing resource IDs

## 2.18.0 (2021-01-20)

- [CLI] Add the ability to log out of all Pulumi backends at once.
  [#6101](https://github.com/pulumi/pulumi/pull/6101)

- [sdk/go] Added `pulumi.Unsecret` which will take an existing secret output and
  create a non-secret variant with an unwrapped secret value. Also adds,
  `pulumi.IsSecret` which will take an existing output and
  determine if an output has a secret within the output.
  [#6085](https://github.com/pulumi/pulumi/pull/6085)

## 2.17.2 (2021-01-14)

- .NET: Allow `IMock.NewResourceAsync` to return a null ID for component resources.
  Note that this may require mocks written in C# to be updated to account for the
  change in nullability.
  [#6104](https://github.com/pulumi/pulumi/pull/6104)

- [automation/go] Add debug logging settings for common automation API operations
  [#6095](https://github.com/pulumi/pulumi/pull/6095)

- [automation/go] Set DryRun on previews so unknowns are identified correctly.
  [#6099](https://github.com/pulumi/pulumi/pull/6099)

- [sdk/python] Fix python 3.6 support by removing annotations import.
  [#6109](https://github.com/pulumi/pulumi/pull/6109)

- [sdk/nodejs] Added `pulumi.unsecret` which will take an existing secret output and
  create a non-secret variant with an unwrapped secret value. Also adds,
  `pulumi.isSecret` which will take an existing output and
  determine if an output has a secret within the output.
  [#6086](https://github.com/pulumi/pulumi/pull/6086)

- [sdk/python] Added `pulumi.unsecret` which will take an existing secret output and
  create a non-secret variant with an unwrapped secret value. Also adds,
  `pulumi.is_secret` which will take an existing output and
  determine if an output has a secret within the output.
  [#6111](https://github.com/pulumi/pulumi/pull/6111)

## 2.17.1 (2021-01-13)

- Fix an issue with go sdk generation where optional strict enum values
  could not be omitted. Note - this is a breaking change to go sdk's enum
  values. However we currently only support strict enums in the azure-nextgen provider's schema.
  [#6069](https://github.com/pulumi/pulumi/pull/6069)

- Fix an issue where python debug messages print unexpectedly.
  [#6967](https://github.com/pulumi/pulumi/pull/6067)

- [CLI] Add `version` to the stack history output to be able to
  correlate events back to the Pulumi SaaS
  [#6063](https://github.com/pulumi/pulumi/pull/6063)

- Fix a typo in the unit testing mocks to get the outputs
  while registering them
  [#6040](https://github.com/pulumi/pulumi/pull/6040)

- [sdk/dotnet] Moved urn value retrieval into if statement
  for MockMonitor
  [#6081](https://github.com/pulumi/pulumi/pull/6081)

- [sdk/dotnet] Added `Pulumi.Output.Unsecret` which will
  take an existing secret output and
  create a non-secret variant with an unwrapped secret value.
  [#6092](https://github.com/pulumi/pulumi/pull/6092)

- [sdk/dotnet] Added `Pulumi.Output.IsSecretAsync` which will
  take an existing output and
  determine if an output has a secret within the output.
  [#6092](https://github.com/pulumi/pulumi/pull/6092)

- [sdk/dotnet] Fix looking up empty version in
  `ResourcePackages.TryGetResourceType`.
  [#6084](https://github.com/pulumi/pulumi/pull/6084)

- Python Automation API.
  [#5979](https://github.com/pulumi/pulumi/pull/5979)

- Support recovery workflow (import/export/cancel) in Python Automation API.
  [#6037](https://github.com/pulumi/pulumi/pull/6037)

## 2.17.0 (2021-01-06)

- Respect the `version` resource option for provider resources.
  [#6055](https://github.com/pulumi/pulumi/pull/6055)

- Allow `serializeFunction` to capture secrets.
  [#6013](https://github.com/pulumi/pulumi/pull/6013)

- [CLI] Allow `pulumi console` to accept a stack name
  [#6031](https://github.com/pulumi/pulumi/pull/6031)

- Support recovery workflow (import/export/cancel) in NodeJS Automation API.
  [#6038](https://github.com/pulumi/pulumi/pull/6038)

- [CLI] Add a confirmation prompt when using `pulumi policy rm`
  [#6034](https://github.com/pulumi/pulumi/pull/6034)

- [CLI] Ensure errors with the Pulumi credentials file
  give the user some information on how to resolve the problem
  [#6044](https://github.com/pulumi/pulumi/pull/6044)

- [sdk/go] Support maps in Invoke outputs and Read inputs
  [#6014](https://github.com/pulumi/pulumi/pull/6014)

## 2.16.2 (2020-12-23)

- Fix a bug in the core engine that could cause previews to fail if a resource with changes had
  unknown output property values.
  [#6006](https://github.com/pulumi/pulumi/pull/6006)

## 2.16.1 (2020-12-22)

- Fix a panic due to unsafe concurrent map access.
  [#5995](https://github.com/pulumi/pulumi/pull/5995)

- Fix regression in `venv` creation for python policy packs.
  [#5992](https://github.com/pulumi/pulumi/pull/5992)

## 2.16.0 (2020-12-21)

- Do not read plugins and policy packs into memory prior to extraction, as doing so can exhaust
  the available memory on lower-end systems.
  [#5983](https://github.com/pulumi/pulumi/pull/5983)

- Fix a bug in the core engine where deleting/renaming a resource would panic on update + refresh.
  [#5980](https://github.com/pulumi/pulumi/pull/5980)

- Fix a bug in the core engine that caused `ignoreChanges` to fail for resources being imported.
  [#5976](https://github.com/pulumi/pulumi/pull/5976)

- Fix a bug in the core engine that could cause resources references to marshal improperly
  during preview.
  [#5960](https://github.com/pulumi/pulumi/pull/5960)

- [sdk/dotnet] Add collection initializers for smooth support of Union<T, U> as element type
  [#5938](https://github.com/pulumi/pulumi/pull/5938)

- Fix a bug in the core engine where ComponentResource state would be accessed before initialization.
  [#5949](https://github.com/pulumi/pulumi/pull/5949)

- Prevent a panic by not attempting to show progress for zero width/height terminals.
  [#5957](https://github.com/pulumi/pulumi/issues/5957)

## 2.15.6 (2020-12-12)

- Fix a bug in the Go SDK that could result in dropped resource dependencies.
  [#5930](https://github.com/pulumi/pulumi/pull/5930)

- Temporarily disable resource ref feature.
  [#5932](https://github.com/pulumi/pulumi/pull/5932)

## 2.15.5 (2020-12-11)

- Re-apply fix for running multiple `pulumi` processes concurrently.
  [#5893](https://github.com/pulumi/pulumi/issues/5893)

- [cli] Prevent a panic when using `pulumi import` with local filesystems
  [#5906](https://github.com/pulumi/pulumi/issues/5906)

- [sdk/nodejs] Fix issue that would cause unit tests using mocks to fail with unhandled errors when
  a resource references another resources that's been registered with `registerResourceModule`.
  [#5914](https://github.com/pulumi/pulumi/pull/5914)

- Enable resource reference feature by default.
  [#5905](https://github.com/pulumi/pulumi/pull/5905)

- [codegen/go] Fix Input/Output methods for Go resources.
  [#5916](https://github.com/pulumi/pulumi/pull/5916)

- [sdk/python] Implement getResource in the mock monitor.
  [#5919](https://github.com/pulumi/pulumi/pull/5919)

- [sdk/dotnet] Implement getResource in the mock monitor and fix some issues around
  deserializing resources.
  [#5921](https://github.com/pulumi/pulumi/pull/5921)

## 2.15.4 (2020-12-08)

- Fix a problem where `pulumi import` could panic on an import error due to missing error message.
  [#5884](https://github.com/pulumi/pulumi/pull/5884)
- Correct the system name detected for Jenkins CI. [#5891](https://github.com/pulumi/pulumi/pull/5891)

- Fix python execution for users running Python installed through the Windows App Store
  on Windows 10 [#5874](https://github.com/pulumi/pulumi/pull/5874)

## 2.15.3 (2020-12-07)

- Fix errors when running `pulumi` in Windows-based CI environments.
  [#5879](https://github.com/pulumi/pulumi/issues/5879)

## 2.15.2 (2020-12-07)

- Fix a problem where `pulumi import` could panic on importing arrays and sets, due to
  incorrect array resizing logic. [#5872](https://github.com/pulumi/pulumi/pull/5872).

## 2.15.1 (2020-12-04)

- Address potential issues when running multiple `pulumi` processes concurrently.
  [#5857](https://github.com/pulumi/pulumi/pull/5857)

- Automatically install missing Python dependencies.
  [#5787](https://github.com/pulumi/pulumi/pull/5787)

- [cli] Ensure `pulumi stack change-secrets-provider` allows rotating the key for a passphrase provider
  [#5865](https://github.com/pulumi/pulumi/pull/5865/)

## 2.15.0 (2020-12-02)

- [sdk/python] Add deserialization support for enums.
  [#5615](https://github.com/pulumi/pulumi/pull/5615)

- Correctly rename `Pulumi.*.yaml` stack files during a rename that includes an
  organization in its name [#5812](https://github.com/pulumi/pulumi/pull/5812).

- Respect `PULUMI_PYTHON_CMD` in scripts.
  [#5782](https://github.com/pulumi/pulumi/pull/5782)

- Add `PULUMI_BACKEND_URL` environment variable to configure the state backend.
  [#5789](https://github.com/pulumi/pulumi/pull/5789)

- [sdk/dotnet] Add support for dependency injection into TStack instance by adding an overload to `Deployment.RunAsync`. The overload accepts an `IServiceProvider` that is used to create the instance of TStack. Also added a new method `Deployment.TestWithServiceProviderAsync` for testing stacks that use dependency injection.
  [#5723](https://github.com/pulumi/pulumi/pull/5723/)

- [cli] Ensure `pulumi stack change-secrets-provider` allows rotating the key in Azure KeyVault
  [#5842](https://github.com/pulumi/pulumi/pull/5842/)

## 2.14.0 (2020-11-18)

- Propagate secretness of provider configuration through to the statefile. This ensures
  that any configuration values marked as secret (i.e. values set with
  `pulumi config set --secret`) that are used as inputs to providers are encrypted
  before they are stored.
  [#5742](https://github.com/pulumi/pulumi/pull/5742)

- Fix a bug that could prevent `pulumi import` from succeeding.
  [#5730](https://github.com/pulumi/pulumi/pull/5730)

- [Docs] Add support for the generation of Import documentation in the resource docs.
  This documentation will only be available if the resource is importable.
  [#5667](https://github.com/pulumi/pulumi/pull/5667)

- [codegen/go] Add support for ResourceType and isComponent to enable multi-language
  components in Go. This change also generates Input/Output types for all resources
  in downstream Go SDKs.
  [#5497](https://github.com/pulumi/pulumi/pull/5497)

- Support python 3.9 on Windows.
  [#5739](https://github.com/pulumi/pulumi/pull/5739)

- `pulumi-language-go` and `pulumi new` now explicitly requires Go 1.14.0 or greater.
  [#5741](https://github.com/pulumi/pulumi/pull/5741)

- Update .NET `Grpc` libraries to 2.33.1 and `Protobuf` to 3.13.0 (forked to increase
  the recursion limit) [#5757](https://github.com/pulumi/pulumi/pull/5757)

- Fix plugin install failures on Windows.
  [#5759](https://github.com/pulumi/pulumi/pull/5759)

- .NET: Report plugin install errors during `pulumi new`.
  [#5760](https://github.com/pulumi/pulumi/pull/5760)

- Correct error message on KeyNotFoundException against StackReference.
  [#5740](https://github.com/pulumi/pulumi/pull/5740)

- [cli] Small UX change on the policy violations output to render as `type: name`
  [#5773](https://github.com/pulumi/pulumi/pull/5773)

## 2.13.2 (2020-11-06)

- Fix a bug that was causing errors when (de)serializing custom resources.
  [#5709](https://github.com/pulumi/pulumi/pull/5709)

## 2.13.1 (2020-11-06)

- [cli] Ensure `pulumi history` annotes when secrets are unable to be decrypted
  [#5701](https://github.com/pulumi/pulumi/pull/5701)

- Fix a bug in the Python SDK that caused incompatibilities with versions of the CLI prior to
  2.13.0.
  [#5702](https://github.com/pulumi/pulumi/pull/5702)

## 2.13.0 (2020-11-04)

- Add internal scaffolding for using cross-language components from Go.
  [#5558](https://github.com/pulumi/pulumi/pull/5558)

- Support python 3.9.
  [#5669](https://github.com/pulumi/pulumi/pull/5669)

- [cli] Ensure that the CLI doesn't panic when using pulumi watch and using ComponentResources with non-standard naming
  [#5675](https://github.com/pulumi/pulumi/pull/5675)

- [cli] Ensure that the CLI doesn't panic when trying to assemble a graph on a stack that has no snapshot available
  [#5678](https://github.com/pulumi/pulumi/pull/5678)

- Add boolean values to Go SDK
  [#5687](https://github.com/pulumi/pulumi/pull/5687)

## 2.12.1 (2020-10-23)

- [cli] Ensure that the CLI doesn't panic when using pulumi watch and policies are enabled
  [#5569](https://github.com/pulumi/pulumi/pull/5569)

- [cli] Ensure that the CLI doesn't panic when using the JSON output as part of previews
  and policies are enabled
  [#5610](https://github.com/pulumi/pulumi/pull/5610)

## 2.12.0 (2020-10-14)

- NodeJS Automation API.
  [#5347](https://github.com/pulumi/pulumi/pull/5347)

- Improve the accuracy of previews by allowing providers to participate in determining what
  the impact of a change will be on output properties. Previously, Pulumi previews
  conservatively assumed that any output-only properties changed their values when an update
  occurred. For many properties, this was guaranteed to not be the case (because those
  properties are immutable, for example), and by suggesting the value might change, this could
  lead to the preview suggesting additional transitive updates of even replaces that would not
  actually happen during an update. Pulumi now allows the provider to specify the details of
  what properties will change during a preview, allowing them to expose more accurate
  provider-specific knowledge. This change is less conservative than the previous behavior,
  and so in case it causes preview results which are not deemed correct in some case - the
  `PULUMI_DISABLE_PROVIDER_PREVIEW` flag can be set to a truthy value (e.g. `1`) to enable the
  previous and more conservative behavior for previews.
  [#5443](https://github.com/pulumi/pulumi/pull/5443).

- Add an import command to the Pulumi CLI. This command can be used to import existing resources
  into a Pulumi stack.
  [#4765](https://github.com/pulumi/pulumi/pull/4765)

- [cli] Remove eternal loop if a configured passphrase is invalid.
  [#5507](https://github.com/pulumi/pulumi/pull/5507)

- Correctly validate project names during 'pulumi new'
  [#5504](https://github.com/pulumi/pulumi/pull/5504)

- Fixing gzip compression for alternative backends.
  [#5484](https://github.com/pulumi/pulumi/pull/5484)

- Add internal scaffolding for using cross-language components from .NET.
  [#5485](https://github.com/pulumi/pulumi/pull/5485)

- Support self-contained executables as binary option for .NET programs.
  [#5519](https://github.com/pulumi/pulumi/pull/5519)

- [cli] Ensure old secret provider variables are cleaned up when changing between secret providers
  [#5545](https://github.com/pulumi/pulumi/pull/5545)

- [cli] Respect logging verbosity as part of pulumi plugin install commands
  [#5549](https://github.com/pulumi/pulumi/pull/5549)

- [cli] Accept `-f` as a shorthand for `--skip-preview` on `pulumi up`, `pulumi refresh` and `pulumi destroy` operations
  [#5556](https://github.com/pulumi/pulumi/pull/5556)

- [cli] Validate cloudUrl formats before `pulumi login` and throw an error if incorrect format specified
  [#5550](https://github.com/pulumi/pulumi/pull/5545)

- [automation api] Add support for passing a private ssh key for git authentication that doesn't rely on a file path
  [#5557](https://github.com/pulumi/pulumi/pull/5557)

- [cli] Improve user experience when pulumi plugin rm --all finds no plugins
  to remove. The previous behaviour was an error and should not be so.
  [#5547](https://github.com/pulumi/pulumi/pull/5547)

- [sdk/python] Fix ResourceOptions annotations and doc strings.
  [#5559](https://github.com/pulumi/pulumi/pull/5559)

- [sdk/dotnet] Fix HashSet concurrency issue.
  [#5563](https://github.com/pulumi/pulumi/pull/5563)

## 2.11.2 (2020-10-01)

- feat(autoapi): expose EnvVars LocalWorkspaceOption to set in ctor
  [#5499](https://github.com/pulumi/pulumi/pull/5499)

- [sdk/python] Fix secret regression: ensure unwrapped secrets during deserialization
  are rewrapped before being returned.
  [#5496](https://github.com/pulumi/pulumi/pull/5496)

## 2.11.1 (2020-09-30)

- Add internal scaffolding for using cross-language components from Python.
  [#5375](https://github.com/pulumi/pulumi/pull/5375)

## 2.11.0 (2020-09-30)

- Do not oversimplify types for display when running an update or preview.
  [#5440](https://github.com/pulumi/pulumi/pull/5440)

- Pulumi Windows CLI now uploads all VCS information to console
  (fixes [#5014](https://github.com/pulumi/pulumi/issues/5014))
  [#5406](https://github.com/pulumi/pulumi/pull/5406)

- .NET SDK: Support `Output<object>` for resource output properties
  (fixes [#5446](https://github.com/pulumi/pulumi/issues/5446))
  [#5465](https://github.com/pulumi/pulumi/pull/5465)

## 2.10.2 (2020-09-21)

- [sdk/go] Add missing Version field to invokeOptions
  [#5401](https://github.com/pulumi/pulumi/pull/5401)

- Add `pulumi console` command which opens the currently selected stack in the Pulumi console.
  [#5368](https://github.com/pulumi/pulumi/pull/5368)

- Python SDK: Cast numbers intended to be integers to `int`.
  [#5419](https://github.com/pulumi/pulumi/pull/5419)

## 2.10.1 (2020-09-16)

- feat(autoapi): add GetPermalink for operation result
  [#5363](https://github.com/pulumi/pulumi/pull/5363)

- Relax stack name validations for Automation API [#5337](https://github.com/pulumi/pulumi/pull/5337)

- Allow Pulumi to read a passphrase file, via `PULUMI_CONFIG_PASSPHRASE_FILE` to interact
  with the passphrase secrets provider. Pulumi will first try and use the `PULUMI_CONFIG_PASSPHRASE`
  to get the passphrase then will check `PULUMI_CONFIG_PASSPHRASE_FILE` and then all through to
  asking interactively as the final option.
  [#5327](https://github.com/pulumi/pulumi/pull/5327)

- feat(autoapi): Add support for working with private Git repos. Either `SSHPrivateKeyPath`,
  `PersonalAccessToken` or `UserName` and `Password` can be pushed to the `auto.GitRepo` struct
  when interacting with a private repo
  [#5333](https://github.com/pulumi/pulumi/pull/5333)

- Revise the design for connecting an existing language runtime to a CLI invocation.
  Note that this is a protocol breaking change for the Automation API, so both the
  API and the CLI must be updated together.
  [#5317](https://github.com/pulumi/pulumi/pull/5317)

- Automation API - support streaming output for Up/Refresh/Destroy operations.
  [#5367](https://github.com/pulumi/pulumi/pull/5367)

- Automation API - add recovery APIs (cancel/export/import)
  [#5369](https://github.com/pulumi/pulumi/pull/5369)

## 2.10.0 (2020-09-10)

- feat(autoapi): add Upsert methods for stacks
  [#5316](https://github.com/pulumi/pulumi/pull/5316)

- Add IsSelectStack404Error and IsCreateStack409Error
  [#5314](https://github.com/pulumi/pulumi/pull/5314)

- Add internal scaffolding for cross-language components.
  [#5280](https://github.com/pulumi/pulumi/pull/5280)

- feat(autoapi): add workspace scoped envvars to LocalWorkspace and Stack
  [#5275](https://github.com/pulumi/pulumi/pull/5275)

- refactor(autoapi-gitrepo): use Workspace in SetupFn callback
  [#5279](https://github.com/pulumi/pulumi/pull/5279)

- Fix Go SDK plugin acquisition for programs with vendored dependencies
  [#5286](https://github.com/pulumi/pulumi/pull/5286)

- Python SDK: Add support for `Sequence[T]` for array types
  [#5282](https://github.com/pulumi/pulumi/pull/5282)

- feat(autoapi): Add support for non default secret providers in local workspaces
  [#5320](https://github.com/pulumi/pulumi/pull/5320)

- .NET SDK: Prevent a task completion race condition
  [#5324](https://github.com/pulumi/pulumi/pull/5324)

## 2.9.2 (2020-08-31)

- Alpha version of the Automation API for Go
  [#4977](https://github.com/pulumi/pulumi/pull/4977)

- Python SDK: Avoid raising an error when internal properties don't match the
  expected type.
  [#5251](https://github.com/pulumi/pulumi/pull/5251)

- Added `--suppress-permalink` option to suppress the permalink output
  (fixes [#4103](https://github.com/pulumi/pulumi/issues/4103))
  [#5191](https://github.com/pulumi/pulumi/pull/5191)

## 2.9.1 (2020-08-27)

- Python SDK: Avoid raising an error when an output has a type annotation of Any
  and the value is a list or dict.
  [#5238](https://github.com/pulumi/pulumi/pull/5238)

## 2.9.0 (2020-08-19)

- Fix support for CheckFailures in Python Dynamic Providers
  [#5138](https://github.com/pulumi/pulumi/pull/5138)

- Upgrade version of `gocloud.dev`. This ensures that 'AWSKMS' secrets
  providers can now be used with full ARNs rather than just Aliases
  [#5138](https://github.com/pulumi/pulumi/pull/5138)

- Ensure the 'history' command is a subcommand of 'stack'.
  This means that `pulumi history` has been deprecated in favour
  of `pulumi stack history`.
  [#5158](https://github.com/pulumi/pulumi/pull/5158)

- Add support for extracting jar files in archive resources
  [#5150](https://github.com/pulumi/pulumi/pull/5150)

- SDK changes to support Python input/output classes
  [#5033](https://github.com/pulumi/pulumi/pull/5033)

## 2.8.2 (2020-08-07)

- Add nuget badge to README [#5117](https://github.com/pulumi/pulumi/pull/5117)

- Support publishing and consuming Policy Packs using any runtime
  [#5102](https://github.com/pulumi/pulumi/pull/5102)

- Fix regression where any CLI integration for any stack with a default
  secrets provider would sort the config alphabetically and new stacks created
  would get created with an empty map `{}` in the config file
  [#5132](https://github.com/pulumi/pulumi/pull/5132)

## 2.8.1 (2020-08-05)

- Fix a bug where passphrase managers were not being
  recognised correctly when getting the configuration
  for the current stack.
  **Please Note:**
  This specific bug may have caused the stack config
  file to remove the password encryption salt.
  [#5110](https://github.com/pulumi/pulumi/pull/5110)

## 2.8.0 (2020-08-04)

- Add missing MapMap and ArrayArray types to Go SDK
  [#5092](https://github.com/pulumi/pulumi/pull/5092)

- Switch os/user package with luser drop in replacement
  [#5065](https://github.com/pulumi/pulumi/pull/5065)

- Update pip/setuptools/wheel in virtual environment before installing dependencies
  [#5042](https://github.com/pulumi/pulumi/pull/5042)

- Add ability to change a secrets provider for the current stack
  [#5031](https://github.com/pulumi/pulumi/pull/5031)

- Add ability to create a stack based on the config from an existing stack
  [#5062](https://github.com/pulumi/pulumi/pull/5062)

- Python: Improved error message when `virtualenv` doesn't exist
  [#5069](https://github.com/pulumi/pulumi/pull/5069)

- Enable pushing to Artifact Registry in actions
  [#5075](https://github.com/pulumi/pulumi/pull/5075)

## 2.7.1 (2020-07-22)

- Fix logic to parse pulumi venv on github action
  [5038](https://github.com/pulumi/pulumi/pull/5038)

## 2.7.0 (2020-07-22)

- Add pluginDownloadURL field to package definition
  [#4947](https://github.com/pulumi/pulumi/pull/4947)

- Add support for streamInvoke during update
  [#4990](https://github.com/pulumi/pulumi/pull/4990)

- Add ability to copy configuration values between stacks
  [#4971](https://github.com/pulumi/pulumi/pull/4971)

- Add logic to parse pulumi venv on github action
  [#4994](https://github.com/pulumi/pulumi/pull/4994)

- Better performance for stacks with many resources using the .NET SDK
  [#5015](https://github.com/pulumi/pulumi/pull/5015)

- Output PDB files and enable SourceLink integration for .NET assemblies
  [#4967](https://github.com/pulumi/pulumi/pull/4967)

## 2.6.1 (2020-07-09)

- Fix a panic in the display during CLI operations
  [#4987](https://github.com/pulumi/pulumi/pull/4987)

## 2.6.0 (2020-07-08)

- Go program gen: Improved handling for pulumi.Map types
  [#4914](https://github.com/pulumi/pulumi/pull/4914)

- Go SDK: Input type interfaces should declare pointer type impls where appropriate
  [#4911](https://github.com/pulumi/pulumi/pull/4911)

- Fixes issue where base64-encoded GOOGLE_CREDENTIALS causes problems with other commands
  [#4972](https://github.com/pulumi/pulumi/pull/4972)

## 2.5.0 (2020-06-25)

- Go program gen: prompt array conversion, unused range vars, id handling
  [#4884](https://github.com/pulumi/pulumi/pull/4884)

- Go program gen handling for prompt optional primitives
  [#4875](https://github.com/pulumi/pulumi/pull/4875)

- Go program gen All().Apply rewriter
  [#4858](https://github.com/pulumi/pulumi/pull/4858)

- Go program gen improvements (multiline strings, get/lookup disambiguation, invoke improvements)
  [#4850](https://github.com/pulumi/pulumi/pull/4850)

- Go program gen improvements (splat, all, index, traversal, range)
  [#4831](https://github.com/pulumi/pulumi/pull/4831)

- Go program gen improvements (resource range, readDir, fileArchive)
  [#4818](https://github.com/pulumi/pulumi/pull/4818)

- Set default config namespace for Get/Try/Require methods in Go SDK.
  [#4802](https://github.com/pulumi/pulumi/pull/4802)

- Handle invalid UTF-8 characters before RPC calls
  [#4816](https://github.com/pulumi/pulumi/pull/4816)

- Improve typing for Go SDK secret config values
  [#4800](https://github.com/pulumi/pulumi/pull/4800)

- Fix panic on `pulumi up` prompt after preview when filtering and hitting arrow keys.
  [#4808](https://github.com/pulumi/pulumi/pull/4808)

- Ensure GitHub Action authenticates to GCR when `$GOOGLE_CREDENTIALS` specified
  [#4812](https://github.com/pulumi/pulumi/pull/4812)

- Fix `pylint(no-member)` when accessing `resource.id`.
  [#4813](https://github.com/pulumi/pulumi/pull/4813)

- Fix GitHub Actions environment detection for PRs.
  [#4817](https://github.com/pulumi/pulumi/pull/4817)

- Adding language sdk specific docker containers.
  [#4837](https://github.com/pulumi/pulumi/pull/4837)

- Workaround bug in grcpio v1.30.0 by excluding this version from required dependencies.
  [#4883](https://github.com/pulumi/pulumi/pull/4883)

## 2.4.0 (2020-06-10)
- Turn program generation NYIs into diagnostic errors
  [#4794](https://github.com/pulumi/pulumi/pull/4794)

- Improve dev version detection logic
  [#4732](https://github.com/pulumi/pulumi/pull/4732)

- Export `CustomTimeouts` in the Python SDK
  [#4747](https://github.com/pulumi/pulumi/pull/4747)

- Add GitHub Actions CI detection
  [#4758](https://github.com/pulumi/pulumi/pull/4758)

- Allow users to specify base64 encoded strings as GOOGLE_CREDENTIALS
  [#4773](https://github.com/pulumi/pulumi/pull/4773)

- Install and use dependencies automatically for new Python projects.
  [#4775](https://github.com/pulumi/pulumi/pull/4775)

## 2.3.0 (2020-05-27)
- Add F# operators for InputUnion.
  [#4699](https://github.com/pulumi/pulumi/pull/4699)

- Add support for untagged outputs in Go SDK.
  [#4640](https://github.com/pulumi/pulumi/pull/4640)

- Update go-cloud to support all Azure regions
  [#4643](https://github.com/pulumi/pulumi/pull/4643)

- Fix a Regression in .NET unit testing.
  [#4656](https://github.com/pulumi/pulumi/pull/4656)

- Allow `pulumi.export` calls from Python unit tests.
  [#4670](https://github.com/pulumi/pulumi/pull/4670)

- Add support for publishing Python policy packs.
  [#4644](https://github.com/pulumi/pulumi/pull/4644)

- Improve download perf by fetching plugins from a CDN.
  [#4692](https://github.com/pulumi/pulumi/pull/4692)

## 2.2.1 (2020-05-13)
- Add new brew target to fix homebrew builds
  [#4633](https://github.com/pulumi/pulumi/pull/4633)

## 2.2.0 (2020-05-13)

- Fixed ResourceOptions issue with stack references in Python SDK
  [#4553](https://github.com/pulumi/pulumi/pull/4553)

- Add runTask to F# Deployment module
  [#3858](https://github.com/pulumi/pulumi/pull/3858)

- Add support for generating Fish completions
  [#4401](https://github.com/pulumi/pulumi/pull/4401)

- Support map-typed inputs in RegisterResource for Go SDK
  [#4522](https://github.com/pulumi/pulumi/pull/4522)

- Don't call IMocks.NewResourceAsync for the root stack resource
  [#4527](https://github.com/pulumi/pulumi/pull/4527)

- Add ResourceOutput type to Go SDK
  [#4575](https://github.com/pulumi/pulumi/pull/4575)

- Allow secrets to be decrypted when exporting a stack
  [#4046](https://github.com/pulumi/pulumi/pull/4046)

- Commands checking for a confirmation or requiring a `--yes` flag can now be
  skipped by setting `PULUMI_SKIP_CONFIRMATIONS` to `1` or `true`.
  [#4477](https://github.com/pulumi/pulumi/pull/4477)

## 2.1.1 (2020-05-11)

- Add retry support when writing to state buckets
  [#4494](https://github.com/pulumi/pulumi/pull/4494)

## 2.1.0 (2020-04-28)

- Fix infinite recursion bug for Go SDK
  [#4516](https://github.com/pulumi/pulumi/pull/4516)

- Order secretOutputNames when used in stack references
  [#4489](https://github.com/pulumi/pulumi/pull/4489)

- Add support for a `PULUMI_CONSOLE_DOMAIN` environment variable to override the
  behavior for how URLs to the Pulumi Console are generated.
  [#4410](https://github.com/pulumi/pulumi/pull/4410)

- Protect against panic when unprotecting non-existant resources
  [#4441](https://github.com/pulumi/pulumi/pull/4441)

- Add flag to `pulumi stack` to output only the stack name
  [#4450](https://github.com/pulumi/pulumi/pull/4450)

- Ensure Go accessor methods correctly support nested fields of optional outputs
  [#4456](https://github.com/pulumi/pulumi/pull/4456)

- Improve `ResourceOptions.merge` type in Python SDK
  [#4484](https://github.com/pulumi/pulumi/pull/4484)

- Ensure generated Python module names are keyword-safe.
  [#4473](https://github.com/pulumi/pulumi/pull/4473)

- Explicitly set XDG_CONFIG_HOME and XDG_CACHE_HOME env vars for helm in the
  pulumi docker image
  [#4474](https://github.com/pulumi/pulumi/pull/4474)

- Increase the MaxCallRecvMsgSize for all RPC calls.
  [#4455](https://github.com/pulumi/pulumi/pull/4455)

## 2.0.0 (2020-04-16)

- CLI behavior change.  Commands in non-interactive mode (i.e. when `pulumi` has its output piped to
  another process or running on CI) will not default to assuming that `--yes` was passed in.  `--yes` is now
  explicitly required to proceed in non-interactive scenarios. This affects:
  * `pulumi destroy`
  * `pulumi new`
  * `pulumi refresh`
  * `pulumi up`

- Fixed [crashes and hangs](https://github.com/pulumi/pulumi/issues/3528) introduced by usage of
  another library.

- @pulumi/pulumi now requires Node.js version >=10.10.0.

- All data-source invocations are now asynchronous (Promise-returning) by default.

- C# code generation switched to schema.

- .NET API: replace `IDeployment` interface with `DeploymentInstance` class.

- Fix Go SDK secret propagation for Resource inputs/outputs.
  [#4387](https://github.com/pulumi/pulumi/pull/4387)

- Fix Go codegen to emit config packages
  [#4388](https://github.com/pulumi/pulumi/pull/4388)

- Treat config values set with `--path` that start with '0' as strings rather than numbers.
  [#4393](https://github.com/pulumi/pulumi/pull/4393)

- Switch .NET projects to .NET Core 3.1
  [#4400](https://github.com/pulumi/pulumi/pull/4400)

- Avoid unexpected replace on resource with `import` applied on second update.
  [#4403](https://github.com/pulumi/pulumi/pull/4403)

## 1.14.1 (2020-04-13)
- Propagate `additionalSecretOutputs` opt to Read in NodeJS.
  [#4307](https://github.com/pulumi/pulumi/pull/4307)

- Fix handling of `nil` values in Outputs in Go.
  [#4268](https://github.com/pulumi/pulumi/pull/4268)

- Include usage hints for Input types in Go SDK
  [#4279](https://github.com/pulumi/pulumi/pull/4279)

- Fix secretness propagation in Python `apply`.
  [#4273](https://github.com/pulumi/pulumi/pull/4273)

- Fix the `call` mock in Python.
  [#4274](https://github.com/pulumi/pulumi/pull/4274)

- Fix handling of secret values in mock-based tests.
  [#4272](https://github.com/pulumi/pulumi/pull/4272)

- Automatic plugin acquisition for Go
  [#4297](https://github.com/pulumi/pulumi/pull/4297)

- Define merge behavior for resource options in Go SDK
  [#4316](https://github.com/pulumi/pulumi/pull/4316)

- Add overloads to Output.All in .NET
  [#4321](https://github.com/pulumi/pulumi/pull/4321)

- Make prebuilt executables opt-in only for the Go SDK
  [#4338](https://github.com/pulumi/pulumi/pull/4338)

- Support the `binary` option (prebuilt executables) for the .NET SDK
  [#4355](https://github.com/pulumi/pulumi/pull/4355)

- Add helper methods for stack outputs in the Go SDK
  [#4341](https://github.com/pulumi/pulumi/pull/4341)

- Add additional overloads to Deployment.RunAsync in .NET API.
  [#4286](https://github.com/pulumi/pulumi/pull/4286)

- Automate execution of `go mod download` for `pulumi new` Go templates
  [#4353](https://github.com/pulumi/pulumi/pull/4353)

- Fix `pulumi up -r -t $URN` not refreshing only the target
  [#4217](https://github.com/pulumi/pulumi/pull/4217)

- Fix logout with file backend when state is deleted
  [#4218](https://github.com/pulumi/pulumi/pull/4218)

- Fix specific flags for `pulumi stack` being global
  [#4294](https://github.com/pulumi/pulumi/pull/4294)

- Fix error when setting config without value in non-interactive mode
  [#4358](https://github.com/pulumi/pulumi/pull/4358)

- Propagate unknowns in Go SDK during marshal operations
  [#4369](https://github.com/pulumi/pulumi/pull/4369/files)

- Fix Go SDK stack reference helpers to handle nil values
  [#4370](https://github.com/pulumi/pulumi/pull/4370)

- Fix propagation of unknown status for secrets
  [#4377](https://github.com/pulumi/pulumi/pull/4377)

## 1.14.0 (2020-04-01)
- Fix error related to side-by-side versions of `@pulumi/pulumi`.
  [#4235](https://github.com/pulumi/pulumi/pull/4235)

- Allow users to specify an alternate backend URL when using the GitHub Actions container with the env var `PULUMI_BACKEND_URL`.
  [#4243](https://github.com/pulumi/pulumi/pull/4243)

## 1.13.1 (2020-03-27)
- Move to a multi-module repo to enable modules for the Go SDK
  [#4109](https://github.com/pulumi/pulumi/pull/4109)

- Report compile time errors for Go programs during plugin acquisition.
  [#4141](https://github.com/pulumi/pulumi/pull/4141)

- Add missing builtin `MapArray` to Go SDK.
  [#4144](https://github.com/pulumi/pulumi/pull/4144)

- Add aliases to Go SDK codegen pkg.
  [#4157](https://github.com/pulumi/pulumi/pull/4157)

- Discontinue testing on Node 8 (which has been end-of-life since January 2020), and start testing on Node 13.
  [#4156](https://github.com/pulumi/pulumi/pull/4156)

- Add support for enabling Policy Packs with configuration.
  [#3756](https://github.com/pulumi/pulumi/pull/4127)

- Remove obsolete .NET serialization attributes.
  [#4190](https://github.com/pulumi/pulumi/pull/4190)

- Add support for validating Policy Pack configuration.
  [#4179](https://github.com/pulumi/pulumi/pull/4186)

## 1.13.0 (2020-03-18)
- Add support for plugin acquisition for Go programs
  [#4060](https://github.com/pulumi/pulumi/pull/4060)

- Display resource type in PAC violation output
  [#4061](https://github.com/pulumi/pulumi/issues/4061)

- Update to Helm v3 in pulumi Docker image
  [#4090](https://github.com/pulumi/pulumi/pull/4090)

- Add ArrayMap builtin types to Go SDK
  [#4086](https://github.com/pulumi/pulumi/pull/4086)

- Improve documentation of URL formats for `pulumi login`
  [#4059](https://github.com/pulumi/pulumi/pull/4059)

- Add support for stack transformations in the .NET SDK.
  [#4008](https://github.com/pulumi/pulumi/pull/4008)

- Fix `pulumi stack ls` on Windows
  [#4094](https://github.com/pulumi/pulumi/pull/4094)

- Add support for running Python policy packs.
  [#4057](https://github.com/pulumi/pulumi/pull/4057)

## 1.12.1 (2020-03-11)
- Fix Kubernetes YAML parsing error in .NET.
  [#4023](https://github.com/pulumi/pulumi/pull/4023)

- Avoid projects beginning with `Pulumi` to stop cyclic imports
  [#4013](https://github.com/pulumi/pulumi/pull/4013)

- Ensure we can locate Go created application binaries on Windows
  [#4030](https://github.com/pulumi/pulumi/pull/4030)

- Ensure Python overlays work as part of our SDK generation
  [#4043](https://github.com/pulumi/pulumi/pull/4043)

- Fix terminal gets into a state where UP/DOWN don't work with prompts.
  [#4042](https://github.com/pulumi/pulumi/pull/4042)

- Ensure old provider is not used when configuration has changed
  [#4051](https://github.com/pulumi/pulumi/pull/4051)

- Support for unit testing and mocking in the .NET SDK.
  [#3696](https://github.com/pulumi/pulumi/pull/3696)

## 1.12.0 (2020-03-04)
- Avoid Configuring providers which are not used during preview.
  [#4004](https://github.com/pulumi/pulumi/pull/4004)

- Fix missing module import on Windows platform.
  [#3983](https://github.com/pulumi/pulumi/pull/3983)

- Add support for mocking the resource monitor to the NodeJS and Python SDKs.
  [#3738](https://github.com/pulumi/pulumi/pull/3738)

- Reinstate caching of TypeScript compilation.
  [#4007](https://github.com/pulumi/pulumi/pull/4007)

- Remove the need to set PULUMI_EXPERIMENTAL to use the policy and watch commands.
  [#4001](https://github.com/pulumi/pulumi/pull/4001)

- Fix type annotations for `Output.all` and `Output.concat` in Python SDK.
  [#4016](https://github.com/pulumi/pulumi/pull/4016)

- Add support for configuring policies.
  [#4015](https://github.com/pulumi/pulumi/pull/4015)

## 1.11.1 (2020-02-26)
- Fix a regression for CustomTimeouts in Python SDK.
  [#3964](https://github.com/pulumi/pulumi/pull/3964)

- Avoid panic when displaying failed stack policies.
  [#3960](https://github.com/pulumi/pulumi/pull/3960)

- Add support for secrets in the Go SDK.
  [3938](https://github.com/pulumi/pulumi/pull/3938)

- Add support for transformations in the Go SDK.
  [3978](https://github.com/pulumi/pulumi/pull/3938)

## 1.11.0 (2020-02-19)
- Allow oversize protocol buffers for Python SDK.
  [#3895](https://github.com/pulumi/pulumi/pull/3895)

- Avoid duplicated messages in preview/update progress display.
  [#3890](https://github.com/pulumi/pulumi/pull/3890)

- Improve CPU utilization in the Python SDK when waiting for resource operations.
  [#3892](https://github.com/pulumi/pulumi/pull/3892)

- Expose resource options, parent, dependencies, and provider config to policies.
  [#3862](https://github.com/pulumi/pulumi/pull/3862)

- Move .NET SDK attributes to the root namespace.
  [#3902](https://github.com/pulumi/pulumi/pull/3902)

- Support exporting older stack versions.
  [#3906](https://github.com/pulumi/pulumi/pull/3906)

- Disable interactive progress display when no terminal size is available.
  [#3936](https://github.com/pulumi/pulumi/pull/3936)

- Mark `ResourceOptions` class as abstract in the .NET SDK. Require the use of derived classes.
  [#3943](https://github.com/pulumi/pulumi/pull/3943)

## 1.10.1 (2020-02-06)
- Support stack references in the Go SDK.
  [#3829](https://github.com/pulumi/pulumi/pull/3829)

- Fix the Windows release process.
  [#3875](https://github.com/pulumi/pulumi/pull/3875)

## 1.10.0 (2020-02-05)
- Avoid writing checkpoints to backend storage in common case where no changes are being made.
  [#3860](https://github.com/pulumi/pulumi/pull/3860)

- Add information about an in-flight operation to the stack command output, if applicable.
  [#3822](https://github.com/pulumi/pulumi/pull/3822)

- Update `SummaryEvent` to include the actual name and local file path for locally-executed policy packs.

- Add support for aliases in the Go SDK
  [3853](https://github.com/pulumi/pulumi/pull/3853)

- Fix Python Dynamic Providers on Windows.
  [#3855](https://github.com/pulumi/pulumi/pull/3855)

## 1.9.1 (2020-01-27)
- Fix a stack reference regression in the Python SDK.
  [#3798](https://github.com/pulumi/pulumi/pull/3798)

- Fix a buggy assertion in the Go SDK.
  [#3794](https://github.com/pulumi/pulumi/pull/3794)

- Add `--latest` flag to `pulumi policy enable`.

- Breaking change for Policy which removes requirement for version when running `pulumi policy disable`. Add `--version` flag if user wants to specify version of Policy Pack to disable.

- Fix rendering of Policy Packs to ensure they are always displayed.

- Primitive input types in the Go SDK (e.g. Int, String, etc.) now implement the corresponding Ptr type e.g. IntPtr,
  StringPtr, etc.). This is consistent with the output of the Go code generator and is much more ergonomic for
  optional inputs than manually converting to pointer types.
  [#3806](https://github.com/pulumi/pulumi/pull/3806)

- Add ability to specify all versions when removing a Policy Pack.

- Breaking change to Policy command: Change enable command to use `pulumi policy enable <org-name>/<policy-pack-name> latest` instead of a `--latest` flag.

## 1.9.0 (2020-01-22)
- Publish python types for PEP 561
  [#3704](https://github.com/pulumi/pulumi/pull/3704)

- Lock dep ts-node to v8.5.4
  [#3733](https://github.com/pulumi/pulumi/pull/3733)

- Improvements to `pulumi policy` functionality. Add ability to remove & disable Policy Packs.

- Breaking change for Policy which is in Public Preview: Change `pulumi policy apply` to `pulumi policy enable`, and allow users to specify the Policy Group.

- Add Permalink to output when publishing a Policy Pack.

- Add `pulumi policy ls` and `pulumi policy group ls` to list Policy related resources.

- Add `BuildNumber` to CI vars and backend metadata property bag for CI systems that have separate ID and a user-friendly number. [#3766](https://github.com/pulumi/pulumi/pull/3766)

- Breaking changes for the Go SDK. Complete details are in [#3506](https://github.com/pulumi/pulumi/pull/3506).

## 1.8.1 (2019-12-20)

- Fix a panic in `pulumi stack select`.
  [#3687](https://github.com/pulumi/pulumi/pull/3687)

## 1.8.0 (2019-12-19)

- Update version of TypeScript used by Pulumi to `3.7.3`.
  [#3627](https://github.com/pulumi/pulumi/pull/3627)

- Add support for GOOGLE_CREDENTIALS when using Google Cloud Storage backend.
  [#2906](https://github.com/pulumi/pulumi/pull/2906)

  ```sh
   export GOOGLE_CREDENTIALS="$(cat ~/service-account-credentials.json)"
   pulumi login gs://my-bucket
  ```


- Support for using `Config`, `getProject()`, `getStack()`, and `isDryRun()` from Policy Packs.
  [#3612](https://github.com/pulumi/pulumi/pull/3612)

- Top-level Stack component in the .NET SDK.
  [#3618](https://github.com/pulumi/pulumi/pull/3618)

- Add the .NET Core 3.0 runtime to the `pulumi/pulumi` container.
  [#3616](https://github.com/pulumi/pulumi/pull/3616)

- Add `pulumi preview` support for `--refresh`, `--target`, `--replace`, `--target-replace` and
  `--target-dependents` to align with `pulumi up`.
  [#3675](https://github.com/pulumi/pulumi/pull/3675)

- `ComponentResource`s now have built-in support for asynchronously constructing their children.
  [#3676](https://github.com/pulumi/pulumi/pull/3676)

- `Output.apply` (for the JS, Python and .Net sdks) has updated semantics, and will lift dependencies from inner Outputs to the returned Output.
  [#3663](https://github.com/pulumi/pulumi/pull/3663)

- Fix bug in determining PRNumber and BuildURL for an Azure Pipelines CI environment.
  [#3677](https://github.com/pulumi/pulumi/pull/3677)

- Improvements to `pulumi policy` functionality. Add ability to remove & disable Policy Packs.

- Breaking change for Policy which is in Public Preview: Change `pulumi policy apply` to `pulumi policy enable`, and allow users to specify the Policy Group.

## 1.7.1 (2019-12-13)

- Fix [SxS issue](https://github.com/pulumi/pulumi/issues/3652) introduced in 1.7.0 when assigning
  `Output`s across different versions of the `@pulumi/pulumi` SDK.
  [#3658](https://github.com/pulumi/pulumi/pull/3658)

## 1.7.0 (2019-12-11)

- A Pulumi JavaScript/TypeScript program can now consist of a single exported top level function. This
  allows for an easy approach to create a Pulumi program that needs to perform `async`/`await`
  operations at the top-level.
  [#3321](https://github.com/pulumi/pulumi/pull/3321)

  ```ts
  // JavaScript
  module.exports = async () => {
  }

  //TypeScript
  export = async () => {
  }
  ```

## 1.6.1 (2019-11-26)

- Support passing a parent and providers for `ReadResource`, `RegisterResource`, and `Invoke` in the go SDK. [#3563](https://github.com/pulumi/pulumi/pull/3563)

- Fix go SDK ReadResource.
  [#3581](https://github.com/pulumi/pulumi/pull/3581)

- Fix go SDK DeleteBeforeReplace.
  [#3572](https://github.com/pulumi/pulumi/pull/3572)

- Support for setting the `PULUMI_PREFER_YARN` environment variable to opt-in to using `yarn` instead of `npm` for
  installing Node.js dependencies.
  [#3556](https://github.com/pulumi/pulumi/pull/3556)

- Fix regression that prevented relative paths passed to `--policy-pack` from working.
  [#3565](https://github.com/pulumi/pulumi/issues/3564)

## 1.6.0 (2019-11-20)

- Support for config.GetObject and related variants for Golang.
  [#3526](https://github.com/pulumi/pulumi/pull/3526)

- Add support for IgnoreChanges in the go SDK.
  [#3514](https://github.com/pulumi/pulumi/pull/3514)

- Support for a `go run` style workflow. Building or installing a pulumi program written in go is
  now optional.
  [#3503](https://github.com/pulumi/pulumi/pull/3503)

- Re-apply "propagate resource inputs to resource state during preview, including first-class unknown values." The new
  set of changes have additional fixes to ensure backwards compatibility with earlier code. This allows the preview to
  better estimate the state of a resource after an update, including property values that were populated using defaults
  calculated by the provider.
  [#3327](https://github.com/pulumi/pulumi/pull/3327)

- Validate StackName when passing a non-default secrets provider to `pulumi stack init`

- Add support for go1.13.x

- `pulumi update --target` and `pulumi destroy --target` will both error if they determine a
  dependent resource needs to be updated, destroyed, or created that was not was specified in the
  `--target` list.  To proceed with an `update/destroy` after this error, either specify all the
  reported resources as `--target`s, or pass the `--target-dependents` flag to allow necessary
  changes to unspecified dependent targets.

- Support for node 13.x, building with gcc 8 and newer.
  [#3512] (https://github.com/pulumi/pulumi/pull/3512)

- Codepaths which could result in a hang will print a message to the console indicating the problem, along with a link
  to documentation on how to restructure code to best address it.

### Compatibility

- `StackReference.getOutputSync` and `requireOutputSync` are deprecated as they may cause hangs on
  some combinations of Node and certain OS platforms. `StackReference.getOutput` and `requireOutput`
  should be used instead.

## 1.5.2 (2019-11-13)

- `pulumi policy publish` now determines the Policy Pack name from the Policy Pack, and the
  the `org-name` CLI argument is now optional. If not specified; the current user account is
  used.
  [#3459](https://github.com/pulumi/pulumi/pull/3459)

- Refactor the Output API in the Go SDK.
  [#3496](https://github.com/pulumi/pulumi/pull/3496)

## 1.5.1 (2019-11-06)

- Include the .NET language provider in the Windows SDK.

## 1.5.0 (2019-11-06)

- Gracefully handle errors when resources use duplicate aliases.

- Use the update token for renew_lease calls and update the API version to 5.
  [#3348](https://github.com/pulumi/pulumi/pull/3348)

- Improve startup time performance by 0.5-1s by checking for a newer CLI release in parallel.
  [#3441](https://github.com/pulumi/pulumi/pull/3441)

- Add an experimental `pulumi watch` command.
  [#3391](https://github.com/pulumi/pulumi/pull/3391)

## 1.4.1 (2019-11-01)

- Adds a **preview** of .NET support for Pulumi. This code is an preview state and is subject
  to change at any point.

- Fix another colorizer issue that could cause garbled output for messages that did not end in colorization tags.
  [#3417](https://github.com/pulumi/pulumi/pull/3417)

- Verify deployment integrity during import and issue an error if verification fails. The state file can still be
  imported by passing the `--force` flag.
  [#3422](https://github.com/pulumi/pulumi/pull/3422)

- Omit unknowns in resources in stack outputs during preview.
  [#3427](https://github.com/pulumi/pulumi/pull/3427)

- `pulumi update` can now be instructed that a set of resources should be replaced by adding a
  `--replace urn` argument.  Multiple resources can be specified using `--replace urn1 --replace urn2`. In order to
  replace exactly one resource and leave other resources unchanged, invoke `pulumi update --replace urn --target urn`,
  or `pulumi update --target-replace urn` for short.
  [#3418](https://github.com/pulumi/pulumi/pull/3418)

- `pulumi stack` now renders the stack as a tree view.
  [#3430](https://github.com/pulumi/pulumi/pull/3430)

- Support for lists and maps in config.
  [#3342](https://github.com/pulumi/pulumi/pull/3342)

- `ResourceProvider#StreamInvoke` implemented, will be the basis for streaming
  APIs in `pulumi query`.
  [#3424](https://github.com/pulumi/pulumi/pull/3424)

## 1.4.0 (2019-10-24)

- `FileAsset` in the Python SDK now accepts anything implementing `os.PathLike` in addition to `str`.
  [#3368](https://github.com/pulumi/pulumi/pull/3368)

- Fix colorization on Windows 10, and fix a colorizer bug that could cause garbled output for resources with long
  status messages.
  [#3385](https://github.com/pulumi/pulumi/pull/3385)

## 1.3.4 (2019-10-18)

- Remove unintentional console outupt introduced in 1.3.3.

## 1.3.3 (2019-10-17)

- Fix an issue with first-class providers introduced in 1.3.2.

## 1.3.2 (2019-10-16)

- Fix hangs and crashes related to use of `getResource` (i.e. `aws.ec2.getSubnetIds(...)`) methods,
  including frequent hangs on Node.js 12. This fixes https://github.com/pulumi/pulumi/issues/3260)
  and [hangs](https://github.com/pulumi/pulumi/issues/3309).

  Some less common existing styles of using `getResource` calls are also deprecated as part of this
  change, and users should see https://www.pulumi.com/docs/troubleshooting/#synchronous-call for
  details on adjusting their code if needed.

## 1.3.1 (2019-10-09)

- Revert "propagate resource inputs to resource state during preview". These changes had a critical issue that needs
  further investigation.

## 1.3.0 (2019-10-09)

- Propagate resource inputs to resource state during preview, including first-class unknown values. This allows the
  preview to better estimate the state of a resource after an update, including property values that were populated
  using defaults calculated by the provider.
  [#3245](https://github.com/pulumi/pulumi/pull/3245)

- Fetch version information from the Homebrew JSON API for CLIs installed using `brew`.
  [#3290](https://github.com/pulumi/pulumi/pull/3290)

- Support renaming stack projects via `pulumi stack rename`.
  [#3292](https://github.com/pulumi/pulumi/pull/3292)

- Add `helm` to `pulumi/pulumi` Dockerhub container
  [#3294](https://github.com/pulumi/pulumi/pull/3294)

- Make the location of `.pulumi` folder configurable with an environment variable.
  [#3300](https://github.com/pulumi/pulumi/pull/3300) (Fixes [#2966](https://github.com/pulumi/pulumi/issues/2966))

- `pulumi update` can now be scoped to update a single resource by adding a `--target urn` or `-t urn`
  argument.  Multiple resources can be specified using `-t urn1 -t urn2`.

- Adds the ability to provide transformations to modify the properties and resource options that
  will be used for any child resource of a component or stack.
  [#3174](https://github.com/pulumi/pulumi/pull/3174)

- Add resource transformations support in Python. [#3319](https://github.com/pulumi/pulumi/pull/3319)

## 1.2.0 (2019-09-26)

- Support emitting high-level execution trace data to a file and add a debug-only command to view trace data.
  [#3238](https://github.com/pulumi/pulumi/pull/3238)

- Fix parsing of GitLab urls with subgroups.
  [#3239](https://github.com/pulumi/pulumi/pull/3239)

- `pulumi refresh` can now be scoped to refresh a subset of resources by adding a `--target urn` or
  `-t urn` argument.  Multiple resources can be specified using `-t urn1 -t urn2`.

- `pulumi destroy` can now be scoped to delete a single resource (and its dependents) by adding a
  `--target urn` or `-t urn` argument.  Multiple resources can be specified using `-t urn1 -t urn2`.

- Avoid re-encrypting secret values on each checkpoint write. These changes should improve update times for stacks
  that contain secret values.
  [#3183](https://github.com/pulumi/pulumi/pull/3183)

- Add Codefresh CI detection.

- Add `-c` (config array) flag to the `preview` command.

## 1.1.0 (2019-09-11)

- Fix a bug that caused the Python runtime to ignore unhandled exceptions and erroneously report that a Pulumi program executed successfully.
  [#3170](https://github.com/pulumi/pulumi/pull/3170)

- Read operations are no longer considered changes for the purposes of `--expect-no-changes`.
  [#3197](https://github.com/pulumi/pulumi/pull/3197)

- Increase the MaxCallRecvMsgSize for interacting with the gRPC server.
  [#3201](https://github.com/pulumi/pulumi/pull/3201)

- Do not ask for a passphrase in non-interactive sessions (fix [#2758](https://github.com/pulumi/pulumi/issues/2758)).
  [#3204](https://github.com/pulumi/pulumi/pull/3204)

- Support combining the filestate backend (local or remote storage) with the cloud-backed secrets providers (KMS, etc.).
  [#3198](https://github.com/pulumi/pulumi/pull/3198)

- Moved `@pulumi/pulumi` to target `es2016` instead of `es6`.  As `@pulumi/pulumi` programs run
  inside Nodejs, this should not change anything externally as Nodejs already provides es2016
  support. Internally, this makes more APIs available for `@pulumi/pulumi` to use in its implementation.

- Fix the --stack option of the `pulumi new` command.
  ([#3131](https://github.com/pulumi/pulumi/pull/3131) fixes [#2880](https://github.com/pulumi/pulumi/issues/2880))

## 1.0.0 (2019-09-03)

- No significant changes.

## 1.0.0-rc.1 (2019-08-28)

- Print a Welcome to Pulumi message for users during interactive logins to the Pulumi CLI.
  [#3145](https://github.com/pulumi/pulumi/pull/3145)

- Filter the list of templates shown by default during `pulumi new`.
  [#3147](https://github.com/pulumi/pulumi/pull/3147)

## 1.0.0-beta.4 (2019-08-22)

- Fix a crash when using StackReference from the `1.0.0-beta.3` version of
  `@pulumi/pulumi` and `1.0.0-beta.2` or earlier of the CLI.

- Allow Un/MashalProperties to reject Asset and AssetArchive types. (partial fix
  for https://github.com/pulumi/pulumi-kubernetes/issues/737)

## 1.0.0-beta.3 (2019-08-21)

- When using StackReference to fetch output values from another stack, do not mark a value as secret if it was not
  secret in the stack you referenced. (fixes [#2744](https://github.com/pulumi/pulumi/issues/2744)).

- Allow resource IDs to be changed during `pulumi refresh` operations

- Do not crash when renaming a stack that has never been updated, when using the local backend. (fixes
  [#2654](https://github.com/pulumi/pulumi/issues/2654))

- Fix intermittet "NoSuchKey" issues when using the S3 based backend. (fixes [#2714](https://github.com/pulumi/pulumi/issues/2714)).

- Support filting stacks by organization or tags when using `pulumi stack ls`. (fixes [#2712](https://github.com/pulumi/pulumi/issues/),
  [#2769](https://github.com/pulumi/pulumi/issues/2769)

- Explicitly setting `deleteBeforeReplace` to `false` now overrides the provider's decision.
  [#3118](https://github.com/pulumi/pulumi/pull/3118)

- Fail read steps (e.g. the step generated by a call to `aws.s3.Bucket.get()`) if the requested resource does not exist.
  [#3123](https://github.com/pulumi/pulumi/pull/3123)

## 1.0.0-beta.2 (2019-08-13)

- Fix the package version compatibility checks in the NodeJS language host.
  [#3083](https://github.com/pulumi/pulumi/pull/3083)

## 1.0.0-beta.1 (2019-08-13)

- Do not propagate input properties to missing output properties during preview. The old behavior can cause issues that
  are difficult to diagnose in cases where the actual value of the output property differs from the value of the input
  property, and can cause `apply`s to run at unexpected times. If this change causes issues in a Pulumi program, the
  original behavior can be enabled by setting the `PULUMI_ENABLE_LEGACY_APPLY` environment variable to `true`.

- Fix a bug in the GitHub Actions program preventing errors from being rendered in the Actions log on github.com.
  [#3036](https://github.com/pulumi/pulumi/pull/3036)

- Fix a bug in the Node.JS SDK that caused failure details for provider functions to go unreported.
  [#3048](https://github.com/pulumi/pulumi/pull/3048)

- Fix a bug in the Python SDK that caused crashes when using asynchronous data sources.
  [#3056](https://github.com/pulumi/pulumi/pull/3056)

- Fix crash when exporting secrets from a pulumi app
  [#2962](https://github.com/pulumi/pulumi/issues/2962)

- Fix a panic in logger when a secret contains non-printable characters
  [#3074](https://github.com/pulumi/pulumi/pull/3074)

- Check the uniqueness of the project name during pulumi new
  [#3065](https://github.com/pulumi/pulumi/pull/3065)

## 0.17.28 (2019-08-05)

- Retry renaming a temporary folder during plugin installation
  [#3008](https://github.com/pulumi/pulumi/pull/3008)

- Add support for additional Pulumi secrets providers using AWS KMS, Azure KeyVault, Google Cloud
  KMS and HashiCorp Vault.  These secrets providers can be configured at stack creation time using
  `pulumi stack init b --secrets-provider="awskms://alias/LukeTesting?region=us-west-2"`, and ensure
  that all encrypted data associated with the stack is encrypted using the target cloud platform
  encryption keys.  This augments the previous choice between using the app.pulumi.com-managed
  secrets encryption or a fully-client-side local passphrase encryption.
  [#2994](https://github.com/pulumi/pulumi/pull/2994)

- Add `Output.concat` to Python SDK [#3006](https://github.com/pulumi/pulumi/pull/3006)

- Add `requireOutput` to `StackReference` [#3007](https://github.com/pulumi/pulumi/pull/3007)

- Arbitrary values can now be exported from a Python app. This includes dictionaries, lists, class
  instances, and the like. Values are treated as "plain old python data" and generally kept as
  simple values (like strings, numbers, etc.) or the simple collections supported by the Pulumi data model (specifically, dictionaries and lists).

- Fix `get_secret` in Python SDK always returning None.

- Make `pulumi.runtime.invoke` synchronous in the Python SDK [#3019](https://github.com/pulumi/pulumi/pull/3019)

- Fix a bug in the Python SDK that caused input properties that are coroutines to be awaited twice.
  [#3024](https://github.com/pulumi/pulumi/pull/3024)

### Compatibility

- Deprecated functions in `@pulumi/pulumi` will now issue warnings if you call them.  Please migrate
  off of these functions as they will be removed in a future release.  The deprecated functions are.
  1. `function computeCodePaths(extraIncludePaths?: string[], ...)`.  Use the `computeCodePaths`
     overload that takes a `CodePathOptions` instead.
  2. `function serializeFunctionAsync`. Please use `serializeFunction` instead.

## 0.17.27 (2019-07-29)

- Fix an error message from the logging subsystem which was introduced in v0.17.26
  [#2989](https://github.com/pulumi/pulumi/pull/2997)

- Add support for property paths in `ignoreChanges`, and pass `ignoreChanges` to providers
  [#3005](https://github.com/pulumi/pulumi/pull/3005). This allows differences between the actual and desired
  state of the resource that are not captured by differences in the resource's inputs to be ignored (including
  differences that may occur due to resource provider bugs).

## 0.17.26 (2019-07-26)

- Add `get_object`, `require_object`, `get_secret_object` and `require_secret_object` APIs to Python
  `config` module [#2959](https://github.com/pulumi/pulumi/pull/2959)

- Fix unexpected provider replacements when upgrading from older CLIs and older providers
  [pulumi/pulumi-kubernetes#645](https://github.com/pulumi/pulumi-kubernetes/issues/645)

- Add *Python* support for renaming resources via the `aliases` resource option.  Adding aliases
  allows new resources to match resources from previous deployments which used different names,
  maintaining the identity of the resource and avoiding replacements or re-creation of the resource.
  This was previously added to the *JavaScript* sdk in 0.17.15.
  [#2974](https://github.com/pulumi/pulumi/pull/2974)

## 0.17.25 (2019-07-19)

- Support for Dynamic Providers in Python [#2900](https://github.com/pulumi/pulumi/pull/2900)

## 0.17.24 (2019-07-19)

- Fix a crash when two different versions of `@pulumi/pulumi` are used in the same Pulumi program
  [#2942](https://github.com/pulumi/pulumi/issues/2942)

## 0.17.23 (2019-07-16)
- `pulumi new` allows specifying a local path to templates (resolves
  [#2672](https://github.com/pulumi/pulumi/issues/2672))

- Fix an issue where a file archive created on Windows would contain back-slashes
  [#2784](https://github.com/pulumi/pulumi/issues/2784)

- Fix an issue where output values of a resource would not be present when they
  contained secret values, when using Python.

- Fix an issue where emojis are printed in non-interactive mode. (fixes
  [#2871](https://github.com/pulumi/pulumi/issues/2871))

- Promises/Outputs can now be directly exported as the top-level (i.e. not-named) output of a Stack.
  (fixes [#2910](https://github.com/pulumi/pulumi/issues/2910))

- Add support for importing existing resources to be managed using Pulumi. A resource can be imported
  by setting the `import` property in the resource options bag when instantiating a resource. In order to
  successfully import a resource, its desired configuration (i.e. its inputs) must not differ from its
  actual configuration (i.e. its state) as calculated by the resource's provider.
- Better error message for missing npm on `pulumi new` (fixes [#1511](https://github.com/pulumi/pulumi/issues/1511))

- Add the ability to pass a customTimeouts object from the providers across the engine
  to resource management. (fixes [#2655](https://github.com/pulumi/pulumi/issues/2655))

### Breaking Changes

- Defer to resource providers in all cases where the engine must determine whether or not a resource
  has changed. Note that this can expose bugs in the resources providers that cause diffs to be
  present even if the desired configuration matches the actual state of the resource: in these cases,
  users can set the `PULUMI_ENABLE_LEGACY_DIFF` environment variable to `1` or `true` to enable the
  old diff behavior. https://github.com/pulumi/pulumi/issues/2971 lists the known provider bugs
  exposed by these changes and links to appropriate workarounds or tracking issues.

## 0.17.22 (2019-07-11)

- Improve update performance in cases where a large number of log messages are
  reported during an update.

## 0.17.21 (2019-06-26)

- Python SDK fix for a crash resulting from a KeyError if secrets were used in configuration.

- Fix an issue where a secret would not be encrypted in the state file if it was
  a property of a resource which was used as a stack output (fixes
  [#2862](https://github.com/pulumi/pulumi/issues/2862))

## 0.17.20 (2019-06-23)

- SDK fix for crash that could occasionally happen if there were multiple identical aliases to the
  same Resource.

## 0.17.19 (2019-06-23)

- Engine fix for crash that could occasionally happen if there were multiple identical aliases to
  the same Resource.

## 0.17.18 (2019-06-20)

- Allow setting backend URL explicitly in `Pulumi.yaml` file

- `StackReference` now has a `.getOutputSync` function to retrieve exported values from an existing
  stack synchronously.  This can be valuable when creating another stack that wants to base
  flow-control off of the values of an existing stack (i.e. importing the information about all AZs
  and basing logic off of that in a new stack). Note: this only works for importing values from
  Stacks that have not exported `secrets`.

- When the environment variable `PULUMI_TEST_MODE` is set to `true`, the
  Python runtime will now behave as if
  `pulumi.runtime.settings._set_test_mode_enabled(True)` had been called. This
  mirrors the behavior for NodeJS programs (fixes [#2818](https://github.com/pulumi/pulumi/issues/2818)).

- Resources that are only 'read' will no longer be displayed in the terminal tree-display anymore.
  These ended up heavily cluttering the display and often meant that programs without updates still
  showed a bunch of resources that weren't important.  There will still be a message displayed
  indicating that a 'read' has happened to help know that these are going on and that the program is making progress.

## 0.17.17 (2019-06-12)

### Improvements

- docs(login): escape codeblocks, and add object store state instructions
  [#2810](https://github.com/pulumi/pulumi/pull/2810)
- The API for passing along a custom provider to a ComponentResource has been simplified.  You can
  now just say `new SomeComponentResource(name, props, { provider: awsProvider })` instead of `new
  SomeComponentResource(name, props, { providers: { "aws" : awsProvider } })`
- Fix a bug where the path provided to a URL in `pulumi login` is lost are dropped, so if you `pulumi login
  s3://bucketname/afolder`, the Pulumi files will be inside of `s3://bucketname/afolder/.pulumi` rather than
  `s3://bucketname/.pulumi` (thanks, [@bigkraig](https://github.com/bigkraig)!).  **NOTE**: If you have been
  logging in to the s3 backend with a path after the bucket name, you will need to either move the .pulumi
  folder in the bucket to the correct location or log in again without the path prefix to see your previous
  stacks.
- Fix a crash that would happen if you ran `pulumi stack output` against an empty stack (fixes
  [pulumi/pulumi#2792](https://github.com/pulumi/pulumi/issues/2792)).
- Unparented Pulumi `CustomResource`s now support calling `.getProvider(...)` on them.

## 0.17.16 (2019-06-06)

### Improvements

- Fixed a bug that caused an assertion when dealing with unchanged resources across version upgrades.

## 0.17.15 (2019-06-05)

### Improvements

- Pulumi now allows Python programs to "read" existing resources instead of just creating them. This feature enables
  Pulumi Python packages to expose ".get()" methods that allow for reading of resources that already exist.
- Support for referencing the outputs of other Pulumi stacks has been added to the Pulumi Python libraries via the
  `StackReference` type.
- Add CI system detection for Bitbucket Pipelines.
- Pulumi now tolerates changes in default providers in certain cases, which fixes an issue where users would see
  unexpected replaces when upgrading a Pulumi package.
- Add support for renaming resources via the `aliases` resource option.  Adding aliases allows new resources to match
  resources from previous deployments which used different names, maintaining the identity of the resource and avoiding
  replacements or re-creation of the resource.
- `pulumi plugin install` gained a new optional argument `--server` which can be used to provide a custom server to be
  used when downloading a plugin.

## 0.17.14 (2019-05-28)

### Improvements

- `pulumi refresh` now tries to install any missing plugins automatically like
  `pulumi destroy` and `pulumi update` do (fixes [pulumi/pulumi#2669](https://github.com/pulumi/pulumi/issues/2669)).
- `pulumi whoami` now outputs the URL of the currently connected backend.
- Correctly suppress stack outputs when serializing previews to JSON, i.e. `pulumi preview --json --suppress-outputs`.
  Fixes [pulumi/pulumi#2765](https://github.com/pulumi/pulumi/issues/2765).

## 0.17.13 (2019-05-21)

### Improvements

- Fix an issue where creating a first class provider would fail if any of the
  configuration values for the providers were secrets. (fixes [pulumi/pulumi#2741](https://github.com/pulumi/pulumi/issues/2741)).
- Fix an issue where when using `--diff` or looking at details for a proposed
  updated, the CLI might print text like: `<{%reset%}>
  --outputs:--<{%reset%}>` instead of just `--outputs:--`.
- Fixes local login on Windows.  Specifically, windows local paths are properly understood and
  backslashes `\` are not converted to `__5c__` in paths.
- Fix an issue where some operations would fail with `error: could not deserialize deployment: unknown secrets provider type`.
- Fix an issue where pulumi might try to replace existing resources when upgrading to the newest version of some resource providers.

## 0.17.12 (2019-05-15)

### Improvements

- Pulumi now tells you much earlier when the `--secrets-provider` argument to
  `up` `init` or `new` has the wrong value. In addition, supported values are
  now listed in the help text. (fixes [pulumi/pulumi#2727](https://github.com/pulumi/pulumi/issues/2727)).
- Pulumi no longer prompts for your passphrase twice during operations when you
  are using the passphrase based secrets provider. (fixes [pulumi/pulumi#2729](https://github.com/pulumi/pulumi/issues/2729)).
- Fix an issue where complex inputs to a resource which contained secret values
  would not be stored correctly.
- Fix a panic during property diffing when comparing two secret arrays.

## 0.17.11 (2019-05-13)

### Major Changes

#### Secrets and Pluggable Encryption

- The Pulumi engine and Python and NodeJS SDKs now have support for tracking values as "secret" to ensure they are
  encrypted when being persisted in a state file. `[pulumi/pulumi#397](https://github.com/pulumi/pulumi/issues/397)`

  Any existing value may be turned into a secret by calling `pulumi.secret(<value>)` (NodeJS) or
  `Output.secret(<value>`) (Python).  In both cases, the returned value is an output which may be passed around
  like any other.  If this value flows into a resource, the plaintext will not be stored in the state file, but instead
  It will be encrypted, just like values added to config with `pulumi config set --secret`.

  You can verify that values are being stored as you expect by running `pulumi stack export`, When values are encrypted
  in the state file, they appear as an object with a special signature key and a ciphertext property.

  When outputs of a stack are secrets, `pulumi stack output` will show `[secret]` as the value, by default.  You can
  pass `--show-secrets` to `pulumi stack output` in order to see the actual raw value.

- When storing state with the Pulumi Service, you may now elect to use the passphrase based encryption for both secret
  configuration values and values that are encrypted in a state file.  To use this new feature, pass
  `--secrets-provider passphrase` to `pulumi new` or `pulumi stack init` when you initally create the stack. When you
  create the stack, you will be prompted for a passphrase (or if `PULUMI_CONFIG_PASSPHRASE` is set, it will be used).
  This passphrase is used to generate a unique key for your stack, and config values and encrypted state values are
  encrypted using AES-256-GCM. The key is derived from your passphrase, and while information to re-create it when
  provided with your passphrase is stored in both the `Pulumi.<stack-name>.yaml` file and the state file for your stack,
  this information can not be used to recover the key. When using this mode, the Pulumi Service is unable to decrypt
  either your secret configuration values or and secret values in your state file.

  We will be adding gestures to move existing stacks managed by the service to use passphrase based encryption soon
  as well as gestures to change the passphrase for an existing stack.

** Note **

Stacks with encrypted secrets in their state files can only be managed by 0.17.11 or later of the CLI. Attempting
to use a previous version of the CLI with these stacks will result in an error.

Fixes #397

### Improvements

- Add support for Azure Pipelines in CI environment detection.
- Minor fix to how Azure repository information is extracted to allow proper grouping of Azure
  repositories when various remote URLs are used to pull the repository.

## 0.17.10 (2019-05-02)

### Improvements

- Fixes issue introduced in 0.17.9 where local-login broke on Windows due to the new support for
  `s3://`, `azblob://` and `gs://` save locations.
- Minor contributing document improvement.
- Warnings from `npm` about missing description, repository, and license fields in package.json are
  now suppressed when `npm install` is run from `pulumi new` (via `npm install --loglevel=error`).
- Depend on newer version of gRPC package in the NodeJS SDK. This version has
  prebuilt binaries for Node 12, which should make installing `@pulumi/pulumi`
  more reliable when running on Node 12.

## 0.17.9 (2019-04-30)

### Improvements

- `pulumi login` now supports `s3://`, `azblob://` and `gs://` paths (on top of `file://`) for
  storing stack information. These are passed the location of a desired bucket for each respective
  cloud provider (i.e. `pulumi login s3://mybucket`).  Pulumi artifacts (like the
  `xxx.checkpoint.json` file) will then be stored in that bucket.  Credentials for accessing the
  bucket operate in the normal manner for each cloud provider.  i.e. for AWS this can come from the
  environment, or your `.aws/credentials` file, etc.
- The pulumi version update check can be skipped by setting the environment variable
  `PULUMI_SKIP_UPDATE_CHECK` to `1` or `true`.
- Fix an issue where the stack would not be selected when an existing stack is specified when running
  `pulumi new <template> -s <existing-stack>`.
- Add a `--json` flag (`-j` for short) to the `preview` command. This allows basic serialization of a plan,
  including the anticipated set of deployment steps, list of diagnostics messages, and summary information.
  Each step includes deeply serialized information about the resource state and step metadata itself. This
  is part of ongoing work tracked in [pulumi/pulumi#2390](https://github.com/pulumi/pulumi/issues/2390).

## 0.17.8 (2019-04-23)

### Improvements

- Add a new `ignoreChanges` option to resource options to allow specifying a list of properties to
  ignore for purposes of updates or replacements.  [#2657](https://github.com/pulumi/pulumi/pull/2657)
- Fix an engine bug that could lead to incorrect interpretation of the previous state of a resource leading to
  unexpected Update, Replace or Delete operations being scheduled. [#2650]https://github.com/pulumi/pulumi/issues/2650)
- Build/push `pulumi/actions` container to [DockerHub](https://hub.docker.com/r/pulumi/actions) with new SDK releases [#2646](https://github.com/pulumi/pulumi/pull/2646)

## 0.17.7 (2019-04-17)

### Improvements

- A new "test mode" can be enabled by setting the `PULUMI_TEST_MODE` environment variable to
  `true` in either the Node.js or Python SDK. This new mode allows you to unit test your Pulumi programs
  using standard test harnesses, without needing to run the program using the Pulumi CLI. In this mode, limited
  functionality is available, however basic resource object allocation with input properties will work.
  Note that no actual engine operations will occur in this mode, and that you'll need to use the
  `PULUMI_CONFIG`, `PULUMI_NODEJS_PROJECT`, and `PULUMI_NODEJS_STACK` environment variables to control settings
  the CLI would have otherwise managed for you.

## 0.17.6 (2019-04-11)

### Improvements

- `refresh` will now warn instead of returning an error when it notices a resource is in an
  unhealthy state. This is in service of https://github.com/pulumi/pulumi/issues/2633.

## 0.17.5 (2019-04-08)

### Improvements
- Correctly handle the case where we would fail to detect an archive type if the filename included a dot in it. (fixes [pulumi/pulumi#2589](https://github.com/pulumi/pulumi/issues/2589))
- Make `Config`'s constructor's `name` argument optional in Python, for consistency with our Node.js SDK. If it isn't
  supplied, the current project name is used as the default.
- `pulumi logs` will now display log messages from Google Cloud Functions.

## 0.17.4 (2019-03-26)

### Improvements

- Don't print the `error:` prefix when Pulumi exists because of a declined confirmation prompt (fixes [pulumi/pulumi#458](https://github.com/pulumi/pulumi/issues/2070))
- Fix issue where `Outputs` produced by `pulumi.interpolate` might have values which could
  cause validation errors due to them containing the text `<computed>` during previews.

## 0.17.3 (2019-03-26)

### Improvements

- A new command, `pulumi stack rename` was added. This allows you to change the name of an existing stack in a project. Note: When a stack is renamed, the `pulumi.getStack` function in the SDK will now return a new value. If a stack name is used as part of a resource name, the next `pulumi up` will not understand that the old and new resources are logically the same. We plan to support adding aliases to individual resources so you can handle these cases. See [pulumi/pulumi#458](https://github.com/pulumi/pulumi/issues/458) for discussion on this new feature. For now, if you are unwilling to have `pulumi up` create and destroy these resources, you can rename your stack back to the old name. (fixes [pulumi/pulumi#2402](https://github.com/pulumi/pulumi/issues/2402))
- Fix two warnings that were printed when using a dynamic provider about missing method handlers.
- A bug in the previous version of the Pulumi CLI occasionally caused the Pulumi Engine to load the incorrect resource
  plugin when processing an update. This bug has been fixed in 0.17.3 by performing a deterministic selection of the
  best set of plugins available to the engine before starting up. See
- Add support for serializing JavaScript function that capture [BigInts](https://developer.mozilla.org/en-US/docs/Web/JavaScript/Reference/Global_Objects/BigInt).
- Support serializing arrow-functions with deconstructed parameters.

## 0.17.2 (2019-03-15)

### Improvements

- Show `brew upgrade pulumi` as the upgrade message when the currently running `pulumi` executable
  is running on macOS from the brew install directory.
- Resource diffs that are rendered to the console are now filtered to properties that have semantically-meaningful
  changes where possible.
- `pulumi new` no longer runs an initial deployment after a project is generated for nodejs projects.
  Instead, instructions are printed indicating that `pulumi up` can be used to deploy the project.
- Differences between the state of a refreshed resource and the state described in a Pulumi program are now properly
  detected when using newer providers.
- Differences between a resource's provider-internal properties are no longer displayed in the CLI.
- Pulumi will now install missing plugins on startup. Previously, Pulumi would error if a required plugin was not
  present and a bug in the Pulumi CLI made it common for users using Pulumi in their continuous integration setup to have problems with missing plugins. Starting with 0.17.2, if Pulumi detects that required plugins are missing, it will make an attempt to install the missing plugins before proceeding with the update.

## 0.17.1 (2019-03-06)

### Improvements

- Slight tweak to `Output.apply` signature to help TypeScript infer types better.

## 0.17.0 (2019-03-05)

This update includes several changes to core `@pulumi/pulumi` constructs that will not play nicely
in side-by-side applications that pull in prior versions of this package.  As such, we are rev'ing
the minor version of the package from 0.16 to 0.17.  Recent version of `pulumi` will now detect,
and warn, if different versions of `@pulumi/pulumi` are loaded into the same application.  If you
encounter this warning, it is recommended you move to versions of the `@pulumi/...` packages that
are compatible.  i.e. keep everything on 0.16.x until you are ready to move everything to 0.17.x.

### Improvements

- `Output<T>` now 'lifts' property members from the value it wraps, simplifying common coding patterns.
  For example:

```ts
interface Widget { text: string, x: number, y: number };
var v: Output<Widget>;

var widgetX = v.x;
// `widgetX` has the type Output<number>.
// This is equivalent to writing `v.apply(w => w.x)`
```

Note: this 'lifting' only occurs for POJO values.  It does not happen for `Output<Resource>`s.
Similarly, this only happens for properties.  Functions are not lifted.

- Depending on a **Component** Resource will now depend on all other Resources parented by that
  Resource. This will help out the programming model for Component Resources as your consumers can
  just depend on a Component and have that automatically depend on all the child Resources created
  by that Component.  Note: this does not apply to a **Custom** resource.  Depending on a
  CustomResource will still only wait on that single resource being created, not any other Resources
  that consider that CustomResource to be a parent.

## 0.16.19 (2019-03-04)

- Rolled back change where calling toString/toJSON on an Output would cause a message
  to be logged to the `pulumi` diagnostics stream.

## 0.16.18 (2019-03-01)

- Fix an issue where the Pulumi CLI would load the newest plugin for a resource provider instead of the version that was
  requested, which could result in the Pulumi CLI loading a resource provider plugin that is incompatible with the
  program. This has the potential to disrupt users that previously had working configurations; if you are experiencing
  problems after upgrading to 0.16.17, you can opt-in to the legacy plugin load behavior by setting the environnment
  variable `PULUMI_ENABLE_LEGACY_PLUGIN_SEARCH=1`. You can also install plugins that are missing with the command
  `pulumi plugin install resource <name> <version> --exact`.

### Improvements

- Attempting to convert an [Output<T>] to a string or to JSON will now result in a warning
  message being printed, as well as information on how to rectify the situation.  This is
  to help with diagnosing cryptic problems that can occur when Outputs are accidentally
  concatenated into a string in some part of the program.

- Fixes incorrect closure serialization issue (https://github.com/pulumi/pulumi/pull/2497)

- `pulumi` will now check that all versions of `@pulumi/pulumi` are compatible in your node_modules
  folder, and will issue a warning message if not.  To be compatible, the versions of
  `@pulumi/pulumi` must agree on their major and minor versions.  Running incompatible versions is
  not something that will be blocked, but it is discouraged as it may lead to subtle problems if one
  version of `@pulumi/pulumi` is loaded and passes objects to/from an incompatible version.

## 0.16.17 (2019-02-27)

### Improvements

- Rolling back the change:
  "Depending on a Resource will now depend on all other Resource's parented by that Resource."

  Unforeseen problems cropped up that caused deadlocks.  Removing this change until we can
  have a high quality solution without these issues.

## 0.16.16 (2019-02-24)

### Improvements

- Fix deadlock with resource dependencies (https://github.com/pulumi/pulumi/issues/2470)

## 0.16.15 (2019-02-22)

### Improvements

- When trying to `stack rm` a stack managed by pulumi.com that has resources, the error message now informs you to pass `--force` if you really want to remove a stack that still has resources under management, as this would orphan these resources (fixes [pulumi/pulumi#2431](https://github.com/pulumi/pulumi/issues/2431)).
- Enabled Python programs to delete resources in parallel (fixes [pulumi/pulumi#2382](https://github.com/pulumi/pulumi/issues/2382)). If you are using Python 2, you should upgrade to Python 3 or else you may experience problems when deleting resources.
- Fixed an issue where Python programs would occasionally fail during preview with errors about empty IDs being passed
  to resources. ([pulumi/pulumi#2450](https://github.com/pulumi/pulumi/issues/2450))
- Return an error from `pulumi stack tag` commands when using the `--local` mode.
- Depending on a Resource will now depend on all other Resource's parented by that Resource.
  This will help out the programming model for Component Resources as your consumers can just
  depend on a Component and have that automatically depend on all the child Resources created
  by that Component.

## 0.16.14 (2019-01-31)

### Improvements

- Fix a regression in `@pulumi/pulumi` introduced by 0.16.13 where an update could fail with an error like:

```
Diagnostics:
  pulumi:pulumi:Stack (my-great-stack):
    TypeError: resproto.InvokeRequest is not a constructor
        at Object.<anonymous> (.../node_modules/@pulumi/pulumi/runtime/invoke.js:58:25)
        at Generator.next (<anonymous>)
        at fulfilled (.../node_modules/@pulumi/pulumi/runtime/invoke.js:17:58)
        at <anonymous>
```

We appologize for the regression.  (fixes [pulumi/pulumi#2414](https://github.com/pulumi/pulumi/issues/2414))

- Individual resources may now be explicitly marked as requiring delete-before-replace behavior. This can be used e.g. to handle explicitly-named resources that may not be able to be replaced in the usual manner.

## 0.16.13 (2019-01-31)

### Major Changes

- When used in conjunction with the latest versions of the various language SDKs, the Pulumi CLI is now more precise about the dependent resources that must be deleted when a given resource must be deleted before it can be replaced (fixes [pulumi/pulumi#2167](https://github.com/pulumi/pulumi/issues/2167)).

**NOTE**: As part of the above change, once a stack is updated with v0.16.13, previous versions of `pulumi` will be unable to manage it.

### Improvements

- Issue a more prescriptive error when using StackReference and the name of the stack to reference is not of the form `<organization>/<project>/<stack>`.

## 0.16.12 (2019-01-25)

### Major Changes

- When using the cloud backend, stack names now must only be unique within a project, instead of across your entire account. Starting with version of 0.16.12 the CLI, you can create stacks with duplicate names. If an account has multiple stacks with the same name across different projects, you must use 0.16.12 or later of the CLI to manage them.

**BREAKING CHANGE NOTICE**: As part of the above change, when using the 0.16.12 CLI (or a later version) the names passed to `StackReference` must be updated to be of the form (`<organization>/<project>/<stack>`) e.g. `acmecorp/infra/dev` to refer to the `dev` stack of the `infra` project in the `acmecorp` organization.

### Improvements

- Add `--json` to `pulumi config`, `pulumi config get`, `pulumi history` and `pulumi plugin ls` to request the output be in JSON.

- Changes to `pulumi new`'s output to improve the experience.

## 0.16.11 (2019-01-16)

### Improvements

- In the nodejs SDK, `pulumi.interpolate` and `pulumi.concat` have been added as convenient ways to combine Output values into strings.

- Added `pulumi history` to show information about the history of updates to a stack.

- When creating a project with `pulumi new` the generated `Pulumi.yaml` file no longer contains the template section, which was unused after creating a project

- In the Python SDK, the `is_dry_run` function just always returned `true`, even when an update (and not a preview) was being preformed. This has been fixed.

- Python programs will no longer deadlock due to exceptions in functions run during applies.

## 0.16.10 (2019-01-11)

### Improvements

- Support for first-class providers in Python.

- Fix a bug where `StackReference` outputs were not updated when changes occured in the referenced stack.

- Added `pulumi stack tag` commands for managing stack tags stored in the cloud backend.

- Link directly to /account/tokens when prompting for an access token.

- Exporting a Resource from an application Stack now exports it as a rich recursive pojo instead of just being an opaque URN (fixes https://github.com/pulumi/pulumi/issues/1858).

## 0.16.9 (2018-12-24)

### Improvements

- Update the error message when When `pulumi` commands fail to detect your project to mention that `pulumi new` can be used to create a new project (fixes [pulumi/pulumi#2234](https://github.com/pulumi/pulumi/issues/2234))

- Added a `--stack` argument (short form `-s`) to `pulumi stack`, `pulumi stack init`, `pulumi state delete` and `pulumi state unprotect` to allow operating on a different stack than the currently selected stack. This brings these commands in line with the other commands that operate on stacks and already provided a `--stack` option (fixes [pulumi/pulumi#1648](https://github.com/pulumi/pulumi/issues/1648))

- Added `Output.all` and `Output.from_input` to the Python SDK.

- During previews and updates, read operations (i.e. calls to `.get` methods) are no longer shown in the output unless they cause any changes.

- Fix a performance regression where `pulumi preview` and `pulumi up` would hang for a few moments at the end of a preview or update, in addition to the overall operation being slower.

## 0.16.8 (2018-12-14)

### Improvements

- Fix an issue that caused panics due to shutting the Jaeger tracing infrastructure down before all traces had finished ([pulumi/pulumi#1850](https://github.com/pulumi/pulumi/issues/1850))

## 0.16.7 (2018-12-05)

### Improvements

- Configuration and stack commands now take a `--config-file` options. This option allows the user to override the file used to fetch and store config information for a stack during the execution of a command.

- Fix an issue where ANSI escape codes would appear in messages printed from the CLI when running on Windows.

- Fix an error about a bad icotl when trying to read sensitive input from the console and standard in was not connected to a terminal.

- The dynamic provider would fail to launch if your `node_modules` folder was non in the default location or had a non standard layout. This has been fixed so we correctly find your `node_modules` folder in the same way node does. (fixes [pulumi/pulumi#2261](https://github.com/pulumi/pulumi/issues/2261))

## 0.16.6 (2018-11-28)

### Major Changes

- When running a Python program, pulumi will now run `python3` instead of `python`, since `python` often points at Python 2.7 binary, and Pulumi requires Python 3.6 or later. The environment variable `PULUMI_PYTHON_CMD` can be used to provide a different binary to run.

### Improvements

- Allow `Output`s in the dependsOn property of `ResourceOptions` (fixes [pulumi/pulumi#991](https://github.com/pulumi/pulumi/issues/991))

- Add a new `StackReference` type to the node SDK which allows referencing an output of another stack (fixes [pulumi/pulumi#109](https://github.com/pulumi/pulumi/issues/109))

- Fix an issue where `pulumi` would not respect common `NO_PROXY` settings (fixes [pulumi/pulumi#2134](https://github.com/pulumi/pulumi/issues/2134))

- The CLI wil now correctly report any output from a Python program which writes to `sys.stderr` (fixes [pulumi/pulumi#1542](https://github.com/pulumi/pulumi/issues/1542))

- Don't install packages by default for Python projects when creating a new project from a template using `pulumi new`. Previously, `pulumi` would install these packages using `pip install` and they would be installed globally when `pulumi` was run outside a virtualenv.

- Fix an issue where `pulumi` could panic during a peview when using a first class provider which was constructed using an output property of another resource (fixes [pulumi/pulumi#2223](https://github.com/pulumi/pulumi/issues/2223))

- Fix an issue where `pulumi` would fail to load resource plugins for newer dev builds.

- Fix an issue where running two copies of `pulumi plugin install` in parallel for the same plugin version could cause one to fail with an error about renaming a directory.

- Fix an issue where if the directory containing the `pulumi` executable was not on the `$PATH` we would fail to load language plugins. We now will also search next to the current running copy of Pulumi (fixes [pulumi/pulumi#1956](https://github.com/pulumi/pulumi/issues/1956))

- Fix an issue where passing a key of the form `foo:config:bar:baz` to `pulumi config set` would succeed but cause errors later when trying to interact with the stack. Setting this value is now blocked eagerly (fixes [pulumi/pulumi#2171](https://github.com/pulumi/pulumi/issues/2171))

## 0.16.5 (2018-11-16)

### Improvements

- Fix an issue where `pulumi plugin install` would fail on Windows with an access deined message.

## 0.16.4 (2018-11-12)

### Major Changes

- If you're using Pulumi with Python, this release removes Python 2.7 support in favor of Python 3.6 and greater. In addition, some members have been renamed. For example the `stack_output` function has been renamed to `export`. All major features of Pulumi work with this release, including parallelism!

### Improvements

- Download plugins to a temporary folder during `pulumi plugin install` to ensure if the operation is canceled, the have downloaded plugin is not used.

- If an update is in progress when `pulumi stack ls` is run, don't show its last update time as "a long time ago".

- Add `--preserve-config` to `pulumi stack rm` which causes Pulumi to keep the `Pulumi.<stack-name>.yaml` when removing a stack.

- Support passing template names to `pulumi up` the same as `pulumi new` does.

- When `-g` or `--generate-only` is passed to `pulumi new`, don't show a confusing message that says it will update a stack.

- Fix an issue where an output property of a resource would change its type during an update in some cases.

- Provide richer detail on the properties during a multi-stage replace.

- Fix `pulumi logs` so it can collect log messages from Lambdas on AWS.

- Pulumi now reports metadata during CI runs on CircleCI, for later display on app.pulumi.com.

- Fix an assert that could fire if a checkpoint had multiple resources with the same URN (which could happen in cases where a delete operation was pending on an old copy of a resource).

- When `$TERM` is set to `dumb`, Pulumi should no longer try to use interactive reading from the terminal, which would fail.

- When displaying elapsed time for an update, round to the nearest second.

- Add the `--json` flag to the `pulumi logs` command.

- Add an `iterable` module to `@pulumi/pulumi` with two helpful combinators `toObject` and `groupBy` to help combine multiple `Output<T>`'s into a single object.

- Pulumi no longer prompts you for confirmation when `--skip-preview` is passed to `pulumi up`. Instead, it just preforms the update as requested.

- Add the `--json` flag to the `pulumi stack ls` command.

- The `--color=always` flag should now be respected in all cases.

- Pulumi now reports metadata about GitLab repositories when doing an update, so they can be shown on app.pulumi.com.

- Pulumi now uses compression when uploading your checkpoint file to the Pulumi service, which should speed up updates where your stack has many resources.

- "First Class" providers used to be shown as changing during previews. This is no longer the case.

## 0.16.3 (2018-11-06)

### Improvements

- Fully support Node 11 [pulumi/pulumi#2101](https://github.com/pulumi/pulumi/pull/2101)

## 0.16.2 (2018-10-29)

### Improvements

- Fix a regression that would cause resource operations to not be processed in parallel when using the latest CLI with a `@pulumi/pulumi` older than 0.16.1 [pulumi/pulumi#2123](https://github.com/pulumi/pulumi/pull/2123)

- Fail with a better error message (and in fewer cases) on Node 11. We hope to have complete support for Node 11 later this week, but for now recommend using Node 10 or earlier. [pulumi/pulumi#2098](https://github.com/pulumi/pulumi/pull/2098)

## 0.16.1 (2018-10-23)

### Improvements

- A new top-level CLI command “pulumi state” was added to assist in making targeted edits to the state of a stack. Two subcommands, “pulumi state delete” and “pulumi state unprotect”, can be used to delete or unprotect individual resources respectively within a Pulumi stack. [pulumi/pulumi#2024](https://github.com/pulumi/pulumi/pull/2024)
- Default to allowing as many parallel operations as possible [pulumi/pulumi#2065](https://github.com/pulumi/pulumi/pull/2065)
- Fixed an issue with the generated type for an Unwrap expression when using TypeScript [pulumi/pulumi#2061](https://github.com/pulumi/pulumi/pull/2061)
- Improve error messages when resource plugins can't be loaded or when a checkpoint is invalid [pulumi/pulumi#2078](https://github.com/pulumi/pulumi/pull/2078)
- Fix link to the Pulumi Web Console in the CLI for a stack [pulumi/pulumi#2075](https://github.com/pulumi/pulumi/pull/2075)
- Attach git commit metadata to Pulumi updates in some additional cases [pulumi/pulumi#2062](https://github.com/pulumi/pulumi/pull/2062) and [pulumi/pulumi#2069](https://github.com/pulumi/pulumi/pull/2069)

## 0.16.0 (2018-10-15)

### Major Changes

#### Improvements to CLI output

Default colors that fit better for both light and dark terminals.  Overall updates to rendering of previews/updates for consistency and simplicity of the display.

#### Parallelized resource deletion

Parallel resource creation and updates were added in `0.15`.  In `0.16`, this has been extended to include deletions, which are now conservatively parallelized based on dependency information. [pulumi/pulumi#1963](https://github.com/pulumi/pulumi/pull/1963)

#### Support for any CI system in the Pulumi GitHub App

The Pulumi GitHub App previously supported just TravisCI.  With this release the `pulumi` CLI now supports configurable CI providers via environment variables.  Thanks [@jen20](https://github.com/jen20)!

### Improvements

In addition to the above features, we've made a handfull of day to day improvements in the CLI:
- Support for `zsh` completions. Thanks to [@Tirke](https://github.com/Tirke)!) [pulumi/pulumi#1967](https://github.com/pulumi/pulumi/pull/1967)
- JSON formatting support for `pulumi stack output`. [pulumi/pulumi#2000](https://github.com/pulumi/pulumi/pull/2000)
- Added a `Dockerfile` for the Pulumi CLI and development environment for use in hosted environments.
- Many improvements for Go development.  Thanks to [@justone](https://github.com/justone)!. [pulumi/pulumi#1954](https://github.com/pulumi/pulumi/pull/1954) [pulumi/pulumi#1955](https://github.com/pulumi/pulumi/pull/1955) [pulumi/pulumi#1965](https://github.com/pulumi/pulumi/pull/1965)
- Extend `pulumi.output` to deeply unwrap `Input`s.  This significantly simplifies working with `Inputs` when building Pulumi components.  [pulumi/pulumi#1915](https://github.com/pulumi/pulumi/pull/1915)

## 0.15.4 (2018-09-28)

### Improvements

- Fix an assert in display code when a resource property transitions from an asset to an archive or the other way around

## 0.15.3 (2018-09-18)

### Improvements

- Improved performance of `pulumi stack ls`
- Fix build authoring so the dynamic provider works for the CLI built by Homebrew (thanks to **[@Tirke](https://github.com/Tirke)**!)

## 0.15.2 (2018-09-11)

### Major Changes

Major features of this release include:

#### Ephemeral status messages

Providers are now able to register "ephmeral" update messages which are shown in the "Info" column in the CLI during an update, but which are not printed at the end of the update. The new version of the `@pulumi/kubernetes` package uses this when printing messages about resource initialization.

#### Local backend

The local backend (which stores your deployment's state file locally, instead of on pulumi.com) has been improved. You can now use `pulumi login --local` or `pulumi login file://<path-to-storage-root>` to select the local backend and control where state files are stored. In addition, older versions of the CLI would behave slightly differently when using the local backend vs pulumi.com, for example, some operations would not show previews before running.  This has been fixed.  When using the local backend, updates print the on disk location of the checkpoint file that was written. The local backend is covered in more detail in [here](https://www.pulumi.com/docs/reference/state/).

#### `pulumi refresh`

We've made a bunch of improvements in `pulumi refresh`. Some of these improve the UI during a refresh (for example, clarifying text about the underyling operations) as well fixing bugs with refreshing certain types of objects (for example CloudFront CDNs).

#### `pulumi up` and `pulumi new`

You can now pass a URL to a Git repository to `pulumi up <url>` to deploy a project without having to manage its source code locally. This works like `pulumi new <url>`, but configures and deploys the project from a temporary directory that will be cleaned up automatically after the update.

`pulumi new` now outputs an error when the current working directory (or directory specified explicitly via the `--dir` flag) is not empty. Additionally, `pulumi new` now runs a preview of an initial update at the end of its operation and asks if you would like to perform the update.

Both `pulumi up` and `pulumi new` now support `-c` flags for specifying config values as arguments (e.g. `pulumi up <url> -c aws:region=us-east-1`).

### Improvements

In addition to the above features, we've made a handfull of day to day improvements in the CLI:

- Support `pulumi` in a projects in a Yarn workspaces. [pulumi/pulumi#1893](https://github.com/pulumi/pulumi/pull/1893)
- Improve error message when there are errors decrypting secret configuration values. [pulumi/pulumi#1815](https://github.com/pulumi/pulumi/pull/1815)
- Don't fail `pulumi up` when plugin discovery fails. [pulumi/pulumi#1745](https://github.com/pulumi/pulumi/pull/1745)
- New helpers for extracting and validating values from `pulumi.Config`. [pulumi/pulumi#1843](https://github.com/pulumi/pulumi/pull/1843)
- Support serializng "factory" functions. [pulumi/pulumi#1804](https://github.com/pulumi/pulumi/pull/1804)

## 0.15.0 (2018-08-13)

### Major Changes

#### Parallelism

Pulumi now performs resource creates and updates in parallel, driven by dependencies in the resource graph. (Parallel deletes are coming in a future release.) If your program has implicit dependencies that Pulumi does not already see as dependencies, it's possible parallel will cause ordering issues. If this happens, you may set the `dependsOn` on property in the `resourceOptions` parameter to any resource. By default, Pulumi allows 10 parallel operations, but the `-p` flag can be used to override this. `-p=1` disables parallelism altogether. Parallelism is supported for Node.js and Go programs, and Python support will come in a future release.

#### First Class Providers

Pulumi now allows creation and configuration of resource providers programmatically. In addition to the default provider instance for each resource, you can also create an explicit version of the provider and configure it explicitly. This can be used to create some resources in a different region from your main deployment, or deploy resources to a programmatically configured Kubernetes cluster, for example. We have [a multi-region deployment example](https://github.com/pulumi/pulumi-aws/blob/master/examples/multiple-regions/index.ts) for illustrative purposes.

#### Status Rich Updates

The Pulumi CLI is now able to report more detailed information from individual resources during an update. This is used, for instance, in the Kubernetes provider, to provide incremental progress output for steps that may take a while to comeplete (such as deployment orchestration). We anticipate leveraging this feature in more places over time.

#### Improved Templating Support

You can now pass a URL to a Git repository to `pulumi new` to install a custom template, enabling you to share common templates across your team. If you pass a simple name, or omit arguments altogether, `pulumi new` behaves as before, using the [templates hosted by Pulumi](https://github.com/pulumi/templates).

#### Native TypeScript support

By default, Pulumi now natively supports TypeScript, so you do not need to run `tsc` explicitly before deploying. (We often forget to do this too!) Simply run `pulumi up`, and the program will be recompiled on the fly before running it.

To use this new support, upgrade your `@pulumi/pulumi` version to 0.15.0, in addition to the CLI. Pulumi prefers JavaScript source to TypeScript source, so if you had been using TypeScript previously, we recommend you make the following changes:

1. Remove the `main` and `typings` directives from `package.json`, as well as the `build` script.
2. Remove the `bin` folder that contained your previously compiled code.
3. You may remove the dependency on `typescript` from your `package.json` as well, since `@pulumi/pulumi` has one.

While a `tsconfig.json` file is no longer required, as Pulumi uses intelligent defaults, other tools like VS Code behave
better when it is present, so you'll probably want to keep it.

#### Closure capturing improvements

We've improved our closure capturing logic, which should allow you to write more idiomatic code in lambda functions that are uploaded to the cloud. Previously, if you wanted to use a module, we required you to write either `require('module')` or `await import('module')` inside your lambda function. In addition, if you wanted to use a helper you defined in another file, you had to require that module in your function as well. With these changes, the following code now works:

```typescript
import * as axios from "axios";
import * as cloud from "@pulumi/cloud-aws";

const api = new cloud.API("api");
api.get("/", async (req, res) => {
    const statusText = (await axios.default.get("https://www.pulumi.com")).statusText;
    res.write(`GET https://www.pulumi.com/ == ${statusText}`).end();
});
```

#### Default value for configuration package

The `pulumi.Config` object can now be created without an argument. When no argument is supplied, the value of the current project is used. This means that application level code can simply do `new pulumi.Confg()` without passing any argument. For library authors, you should continue to pass the name of your package as an argument.

#### Pulumi GitHub App (preview)

The Pulumi GitHub application bridges the gap between GitHub (source code, pull requests) and Pulumi (cloud resources, stack updates). By installing
the Pulumi GitHub application into your GitHub organization, and then running Pulumi as part of your CI build process, you can now see the results of
stack updates and previews as part of pull requests. This allows you to see the potential impact a change would have on your cloud infrastructure before
merging the code.

The Pulumi GitHub application is still in preview as we work to support more CI systems and provide richer output. For information on how to install the
GitHub application and configure it with your CI system, please [visit our documentation](https://www.pulumi.com/docs/reference/cd-github/) page.

### Improvements

- The CLI no longer emits warnings if it can't detect metadata about your git enlistement (for example, what GitHub project it coresponds to).
- The CLI now only warns about adding a plaintext configuration in cases where it appears likely you may be storing a secret.

## 0.14.3 (2018-07-20)

### Improvements

#### Fixed

- Support empty text assets ([pulumi/pulumi#1599](https://github.com/pulumi/pulumi/pull/1599)).

- When printing message in non-interactive mode, do not keep printing out the worst diagnostic ([pulumi/pulumi#1640](https://github.com/pulumi/pulumi/pull/1640)). When run in non interactive environments (e.g. docker) Pulumi would print duplicate messages to the screen related to a resource when the running Pulumi program was writing to standard out (e.g. if it was invoking a docker build). This no longer happens. The full output from the program continues to be printed at the end of execution.

- Work around a potentially bad assert in the engine ([pulumi/pulumi#1640](https://github.com/pulumi/pulumi/pull/1644)). In some cases, when Pulumi failed to delete a resource as part of an update, future updates would crash with an assert message. This is no longer the case and Pulumi will try to delete the resource it had marked as should be deleted.

#### Added

- Print out a 'still working' message every 20 seconds when in non-interactive mode ([pulumi/pulumi#1616](https://github.com/pulumi/pulumi/pull/1616)). When Pulumi is waiting for a long running resource operation to create (e.g. waiting for an ECS service to become stable after creation), print some output to the console even when running non-interactively. This helps for cases like TravsCI where if output is not written for a while the job is assumed to have hung and is aborted.

- Support the NO_COLOR env variable to suppress any colored output ([pulumi/pulumi#1594](https://github.com/pulumi/pulumi/pull/1594)). Pulumi now respects the `NO_COLOR` environment variable. When set to a truthy value, colors are suppressed from the CLI. In addition, the `--color` flag can now be passed to all `pulumi` commands.

## 0.14.2 (2018-07-03)

### Improvements

- Support -s in `stack {export, graph, import, output}` ([pulumi/pulumi#1572](https://github.com/pulumi/pulumi/pull/1574)). `pulumi stack export`, `pulumi stack graph`, `pulumi stack import` and `pulumi stack output` now support a `-s` or `--stack` flag, which allows them to operate on a different stack that the currently selected one.

## 0.14.1 (2018-06-29)

### Improvements

#### Added

- Add `pulumi whoami` ([pulumi/pulumi#1572](https://github.com/pulumi/pulumi/pull/1572)). `pulumi whoami` will report the account name of the current logged in user. In addition, we now display the name of the current user after `pulumi login`.

#### Fixed

- Don't require `PULUMI_DEBUG_COMMANDS` to be set to use local backend ([pulumi/pulumi#1575](https://github.com/pulumi/pulumi/pull/1575)).

- Improve misleading `pulumi new` summary message ([pulumi/pulumi#1571](https://github.com/pulumi/pulumi/pull/1571)).

- Fix printing out outputs in a pulumi program ([pulumi/pulumi#1531](https://github.com/pulumi/pulumi/pull/1531)). Pulumi now shows the values of output properties after a `pulumi up` instead of requiring you to run `pulumi stack output`.

- Do a better job preventing serialization of unnecessary objects in closure serialization ([pulumi/pulumi#1543](https://github.com/pulumi/pulumi/pull/1543)).  We've improved our analysis when serializing functions. This yeilds smaller code when a function is serialized and prevents errors around unused native code being captured in some cases.

## 0.14.0 (2018-06-15)

### Improvements

#### Added

- Publish to pypi.org ([pulumi/pulumi#1497](https://github.com/pulumi/pulumi/pull/1497)). Pulumi packages are now public on pypi.org!

- Add optional `--dir` flag to `pulumi new` ([pulumi/pulumi#1459](https://github.com/pulumi/pulumi/pull/1459)). The `pulumi new` command now has an optional flag `--dir`, for the directory to place the generated project. If it doesn't exist, it will be created.

- Support Pulumi programs written in Go ([pulumi/pulumi#1456](https://github.com/pulumi/pulumi/pull/1456)). Initial version for Pulumi programs written in Go. While it is not complete, basic resource registration works.

- Allow overriding config location ([pulumi/pulumi#1379](https://github.com/pulumi/pulumi/pull/1379)). Support a new `config` member in `Pulumi.yaml`, which specifies a relative path to a folder where per-stack configuration is stored. The path is relative to the location of `Pulumi.yaml` itself.

- Delete existing resources before replacing, for resources that must be singletons ([pulumi/pulumi#1365](https://github.com/pulumi/pulumi/pull/1365)). For resources where the cloud vendor does not allow multiple resources to exist, such as a mount target in EFS, Pulumi now deletes the existing resource before creating a replacement resource.

#### Changed

- Compute required packages during closure serialization ([pulumi/pulumi#1457](https://github.com/pulumi/pulumi/pull/1457)). Closure serialization now keeps track of the `require`'d packages it sees in the function bodies that are serialized during a call to `serializeFunction`. So, only required packages are uploaded to Lambda.

- Support browser based logins to the CLI ([pulumi/pulumi#1439](https://github.com/pulumi/pulumi/pull/1439)). The Pulumi CLI now has an option to login via a browser. When you are prompted for an access token, you can just hit enter. The CLI then opens a browser to [app.pulumi.com](https://app.pulumi.com) so that you can authenticate.

#### Fixed

- Support better previews in Python by mocking out Unknown values ([pulumi/pulumi#1482](https://github.com/pulumi/pulumi/pull/1482)). During the preview phase of a deployment, computed values were `Unknown` in Python, causing the preview to be empty. This issue is now resolved.

- Issue a better error message if you capture a V8 intrinsic ([pulumi/pulumi#1423](https://github.com/pulumi/pulumi/pull/1423)). It's possible to accidentally take a dependency on a Pulumi deployment-time library, which causes problems when creating a runtime function for AWS Lambda. There is now a better error message when this situation occurs.

## 0.12.2 (2018-05-19)

### Improvements

- Improve the promise leak experience ([pulumi/pulumi#1374](https://github.com/pulumi/pulumi/pull/1374)). Fixes an issue where a promise leak could be erroneously reported. Also, show simple error message by default, unless the environment variable `PULUMI_DEBUG_PROMISE_LEAKS` is set.

## 0.12.1 (2018-05-09)

### Added

- A new all-in-one installer script is now available at [https://get.pulumi.com](https://get.pulumi.com).

- Many enhancements to `pulumi new` ([pulumi/pulumi#1307](https://github.com/pulumi/pulumi/pull/1307)).  The command now interactively walks through creating everything needed to deploy a new stack, including selecting a template, providing a name, creating a stack, setting default configuration, and installing dependencies.

- Several improvements to the `pulumi up` CLI experience ([pulumi/pulumi#1260](https://github.com/pulumi/pulumi/pull/1260)): a tree view display, more details from logs during deployments, and rendering of stack outputs at the end of updates.

### Changed

- (**Breaking**) Remove the `--preview` flag in `pulumi up`, in favor of reintroducing `pulumi preview` ([pulumi/pulumi#1290](https://github.com/pulumi/pulumi/pull/1290)). Also, to accept an update without the interactive prompt, use the `--yes` flag, rather than `--force`.

### Fixed

- Significant performance improvements for `pulumi up` ([pulumi/pulumi#1319](https://github.com/pulumi/pulumi/pull/1319)).

- JavaScript `async` functions in Node 7.6+ now work with Pulumi function serialization ([pulumi/pulumi#1311](https://github.com/pulumi/pulumi/pull/1311).

- Support installation on Windows in folders which contain spaces in their name ([pulumi/pulumi#1300](https://github.com/pulumi/pulumi/pull/1300)).

## 0.12.0 (2018-04-26)

### Added

- Add a `pulumi cancel` command ([pulumi/pulumi#1230](https://github.com/pulumi/pulumi/pull/1230)). This command cancels any in-progress operation for the current stack.

### Changed

- (**Breaking**) Eliminate `pulumi init` requirement ([pulumi/pulumi#1226](https://github.com/pulumi/pulumi/pull/1226)). The `pulumi init` command is no longer required and should not be used for new stacks. For stacks created prior to the v0.12.0 SDK, `pulumi init` should still be run in the project directory if you are connecting to an existing stack. For new projects, stacks will be created under the currently logged in account. After upgrading the CLI, it is necessary to run `pulumi stack select`, as the location of bookkeeping files has been changed. For more information, see [Creating Stacks](https://www.pulumi.com/docs/reference/stack/#create-stack).

- (**Breaking**) Remove the explicit 'pulumi preview' command ([pulumi/pulumi#1170](https://github.com/pulumi/pulumi/pull/1170)). The `pulumi preview` output has now been merged in to the `pulumi up` command. Before an update is run, the preview is shown and you can choose whether to proceed or see more update details. To see just the preview operation, run `pulumi up --preview`.

- Switch to a more streamlined view for property diffs in `pulumi up` ([pulumi/pulumi#1212](https://github.com/pulumi/pulumi/pull/1212)).

- Allow multiple versions of the `@pulumi/pulumi` package to be loaded ([pulumi/pulumi#1209](https://github.com/pulumi/pulumi/pull/1209)). This allows packages and dependencies to be versioned independently.

### Fixed
- When running a `pulumi up` or `destroy` operation, a single ctrl-c will cancel the current operation, waiting for it to complete. A second ctrl-c will terminate the operation immediately. ([pulumi/pulumi#1231](https://github.com/pulumi/pulumi/pull/1231)).

- When getting update logs, get all results ([pulumi/pulumi#1220](https://github.com/pulumi/pulumi/pull/1220)). Fixes a bug where logs could sometimes be truncated in the pulumi.com console.

## 0.11.3 (2018-04-13)

- Switch to a resource-progress oriented view for pulumi preview, update, and destroy operations ([pulumi/pulumi#1116](https://github.com/pulumi/pulumi/pull/1116)). The operations `pulumi preview`, `update` and `destroy` have far simpler output by default, and show a progress view of ongoing operations. In addition, there is a structured component view, showing a parent operation as complete only when all child resources have been created.

- Remove strict dependency on Node v6.10.x ([pulumi/pulumi#1139](https://github.com/pulumi/pulumi/pull/1139)). It is now no longer necessary to use a specific version of Node to run Pulumi programs. Node versions after 6.10.x are supported, as long as they are under **Active LTS** or are the **Current** stable release.

## 0.11.2 (2018-04-06)

### Changed

- (Breaking) Require `pulumi login` before commands that need a backend ([pulumi/pulumi#1114](https://github.com/pulumi/pulumi/pull/1114)). The `pulumi` CLI now requires you to log in to pulumi.com for most operations.

### Fixed

- Improve the error message arising from missing required configurations for resource providers ([pulumi/pulumi#1097](https://github.com/pulumi/pulumi/pull/1097)). The error message now prints all missing configuration keys, along with their descriptions.

## 0.11.0 (2018-03-20)

### Added

- Add a `pulumi new` command to scaffold a project ([pulumi/pulumi#1008](https://github.com/pulumi/pulumi/pull/1008)). Usage is `pulumi new [templateName]`. If template name is not specified, the CLI will prompt with a list of templates. Currently, the templates `javascript`, `python` and `typescript` are available. Templates are defined in the GitHub repo [pulumi/templates](https://github.com/pulumi/templates) and contributions are welcome!

- Python is now a supported language in Pulumi ([pulumi/pulumi#800](https://github.com/pulumi/pulumi/pull/800)). For more information, see [Python documentation](https://www.pulumi.com/docs/reference/python/).

### Changed

- (Breaking) Change the way that configuration is stored ([pulumi/pulumi#986](https://github.com/pulumi/pulumi/pull/986)). To simplify the configuration model, there is no longer a separate notion of project and workspace settings, but only stack settings. The switches `--all` and `--save` are no longer supported; any common settings across stacks must be set on each stack directly. Settings for a stack are stored in a file that is a sibling to `Pulumi.yaml`, named `Pulumi.<stack-name>.yaml`. On first run `pulumi`, will migrate projects from the previous configuration format to the new one. The recommended practice is that developer stacks that are not shared between team members should be added to `.gitignore`, while stack setting files for shared stacks should be checked in to source control. For more information, see the section [Defining and setting stack settings](https://www.pulumi.com/docs/reference/config/#config-stack).

- (Breaking) Eliminate the superfluous `:config` part of configuration keys ([pulumi/pulumi#995](https://github.com/pulumi/pulumi/pull/995)). `pulumi` no longer requires configuration keys to have the string `:config` in them. Using the `:config` string in keys for the object `@pulumi/pulumi.Config` is deprecated and `preview` and `update` show warnings when it is used. Additionally, it is preferred to set keys in the form `aws:region` rather than `aws:config:region`. For compatibility, the old behavior is also supported, but will be removed in a future release. For more information, see the article [Configuration](https://www.pulumi.com/docs/reference/config/).

- (Breaking) Modules are treated as normal values when serialized ([pulumi/pulumi#1030](https://github.com/pulumi/pulumi/pull/1030)). If you need to use a module at runtime, consider either using `require` or `await import` at runtime, or pre-compute what you need and capture the resulting data or objects.

<!-- NOTE: the programming-model article below is still all todos. -->
- (Breaking) Serialize resource registration after inputs resolve ([pulumi/pulumi#964](https://github.com/pulumi/pulumi/pull/964)). Previously, resources were most often created/updated in the order they were seen during the Pulumi program execution. In preparation for supporting parallel resource operations, these operations now run in an order that respects the dependencies between resources (via [`Output`](https://www.pulumi.com/docs/reference/pkg/nodejs/pulumi/pulumi/#Output)), but may not match the order of program execution. This is mostly transparent to Pulumi program authors, but does mean that any missing dependencies will cause your program to fail in unexpected ways. For more information on how such failures manifest and what to do about them, see the article [Programming Model](https://www.pulumi.com/docs/reference/programming-model/).

- Hide secrets from CLI output ([pulumi/pulumi#1002](https://github.com/pulumi/pulumi/pull/1002)). To prevent secret values from being accidentally disclosed in command output or logs, `pulumi` replaces secret values with the string `[secret]`. Inspired by the behavior of [Travis CI](https://travis-ci.org/).

- Change default of where stacks are created ([pulumi/pulumi#971](https://github.com/pulumi/pulumi/pull/971)). If currently logged in to the Pulumi CLI, `stack init` creates a managed stack; otherwise, it creates a local stack. To force a local or remote stack, use the flags `--local` or `--remote`.

### Fixed

- Improve error messages output by the CLI ([pulumi/pulumi#1011](https://github.com/pulumi/pulumi/pull/1011)). RPC endpoint errors have been improved. Errors such as "catastrophic error" and "fatal error" are no longer duplicated in the output.

- Produce better error messages when the main module is not found ([pulumi/pulumi#976](https://github.com/pulumi/pulumi/pull/976)). If you're running TypeScript but have not run `tsc` or your main JavaScript file does not exist, the CLI will print a helpful `info:` message that points to the possible source of the error.

## 0.10.0 (2018-02-27)

> **Note:** The v0.10.0 SDK has a strict dependency on Node.js 6.10.2.

### Added

- Support "force" option when deleting a managed stack.

- Add a `pulumi history` command ([pulumi#636](https://github.com/pulumi/pulumi/issues/636)). For a managed stack, use the `pulumi history` to view deployments of that stack's resources.

### Changed

- (Breaking) Use `npm install` instead of `npm link` to reference the Pulumi SDK `@pulumi/aws`, `@pulumi/cloud`, `@pulumi/cloud-aws`. For more information, see [Pulumi npm packages](https://www.pulumi.com/docs/reference/pkg/nodejs/).

- (Breaking) Explicitly track resource dependencies via `Input` and `Output` types. This enables future improvements to the Pulumi development experience, such as parallel resource creation and enhanced dependency visualization. When a resource is created, all of its output properties are instances of a new type [`pulumi.Output<T>`](https://www.pulumi.com/docs/reference/pkg/nodejs/pulumi/pulumi/#Output). `Output<T>` contains both the value of the resource property and metadata that tracks resource dependencies. Inputs to a resource now accept `Output<T>` in addition to `T` and `Promise<T>`.

### Fixed

- Managed stacks sometimes return a 500 error when requesting logs
- Error when using `float64` attributes using SDK v0.9.9 ([pulumi-terraform#95](https://github.com/pulumi/pulumi-terraform/issues/95))
- `pulumi logs` entries only return first line ([pulumi#857](https://github.com/pulumi/pulumi/issues/857))

## 0.9.13 (2018-02-07)

### Added

- Added the ability to control the upload context to the Pulumi Service. You may now set a `context` property in `Pulumi.yaml`, which is combined with the location of `Pulumi.yaml`. This new path is the root of what is uploaded and can be used during deployment. This allows you to, for example, share common code that is located in a folder in your source tree above the directory `Pulumi.yaml` for the project you are deploying.

- Added additional configuration for docker builds for a container. The `build` property of a container may now either be a string (which is treated as a path to the folder to do a `docker build` in) or an object with properties `context`, `dockerfile` and `args`, which are passed to `docker build`. If unset, `context` defaults to the current working directory, `dockerfile` defaults to `Dockerfile` and `args` default to no arguments.

## 0.9.11 (2018-01-22)

### Added

- Added the ability to import or export a stack's deployment in the Pulumi CLI. This command can be used for either local or managed stacks. There are two new verbs under the command `stack`:
  - `export` writes the current stack's latest deployment to stdout in JSON format.
  - `import` reads a new JSON deployment from stdin and applies it to the current stack.

- A basic progress spinner is displayed during deployment operations.
  - When the Pulumi CLI is run in interactive mode, it displays an animated ASCII spinner
  - When run in non-interactive mode, CLI prints a message that it is still working. For CI systems that kill jobs when there is no CLI output (such as TravisCI), this eliminates the need to create shell scripts that periodically print output.

### Changed

- To make the behavior of local and managed stacks consistent, the Pulumi CLI uses a separate encryption key for each stack, rather than one shared for all stacks. You can now use a different passphrase for different stacks. Similar to managed stacks, you cannot copy and paste an encrypted value from one stack to another in `Pulumi.yaml`. Instead you must manage the value via `pulumi config`.

- The default behavior for `--color` is now `always`. To change this, specify `--color always` or `--color never`. Previously, the value was based on the presence of the flag `--debug`.

- The command `pulumi logs` now defaults to returning one hour of logs and outputs the start time that is  used.

### Fixed

- When a stack is removed, `pulumi` now deletes any configuration it had saved in either the `Pulumi.yaml` file or the workspace.

## 0.9.8 (2017-12-28)

### Added

#### Pulumi Console and managed stacks

New in this release is the [Pulumi Console](https://app.pulumi.com) and stacks that are managed by Pulumi. This is the recommended way to safely deploy cloud applications.
- `pulumi stack init` now creates a Pulumi managed stack. For a local stack, use `--local`.
- All Pulumi CLI commands now work with managed stacks. Login to Pulumi via `pulumi login`.
- The [Pulumi Console](https://app.pulumi.com) provides a management experience for stacks. You can view the currently deployed resources (along with the AWS ARNs) and see logs from the last update operation.

#### Components and output properties

- Support for component resources([pulumi #340](https://github.com/pulumi/pulumi/issues/340)), enabling grouping of resources into logical components. This provides an improved view of resources during `preview` and `update` operations in the CLI ([pulumi #417](https://github.com/pulumi/pulumi/issues/417)).

  ```
  + pulumi:pulumi:Stack: (create)
     [urn=urn:pulumi:donna-testing::url-shortener::pulumi:pulumi:Stack::url-shortener-donna-testing]
     + cloud:table:Table: (create)
        [urn=urn:pulumi:donna-testing::url-shortener::cloud:table:Table::urls]
        + aws:dynamodb/table:Table: (create)
              [urn=urn:pulumi:donna-testing::url-shortener::cloud:table:Table$aws:dynamodb/table:Table::urls]
  ```
- A stack can have *output properties*, defined as `export let varName = val`. You can view the last deployed value for the output property using `pulumi stack output varName` or in the Pulumi Console.

#### Resource naming

Resource naming is now more consistent, but there is a new file format for checkpoint files for both local and managed stacks.

> If you created stacks in the 0.8 release, you should destroy them with the 0.8 CLI, then recreate with the 0.9.x CLI.

#### Support for configuration secrets
- Store secrets securely in configuration via `pulumi config set --secret`. chris
- The verbs for `config` are now consistent, via `get`, `set`, and `rm`. See [Consistent config verbs #552](https://github.com/pulumi/pulumi/issues/552).

#### Logging

- [**experimental**] Support for the `pulumi logs` command ([pulumi #527](https://github.com/pulumi/pulumi/issues/527)). These features now work:
  - To see new logs as they arrive, use `--follow`
  - Use `--since` to limit to recent logs, such as `pulumi logs --since=1h`
  - Filter to specific resources with `--resource`. This filters to a particular component and its child resources (if any), such as `pulumi logs --resource examples-todoc57917fa --since 1h`

#### Other features

- Support for `.pulumiignore`, for files that should not be uploaded when deploying a managed stack through Pulumi.
- [Allow overriding a `Pulumi.yaml`'s entry point #575](https://github.com/pulumi/pulumi/issues/575). To specify the entry directory, specify `main` in `Pulumi.yaml`. For instance, `main: a/path/to/main/`.
- Support for *protected* resources. A resource can be marked as `protect: true`, which prevents deletion of the resource. For example, `let res = new MyResource("precious", { .. }, { protect: true });`. To "unprotect" the resource, change `protect: false` then run `pulumi up`. See [Allow resources to be flagged "protected" #689](https://github.com/pulumi/pulumi/issues/689).
- Changed defaults for workspace and stack configuration. See [Workspace configuration is error prone #714](https://github.com/pulumi/pulumi/issues/714).
- [Save configuration under the stack by default](https://github.com/pulumi/pulumi/issues/693).

### Fixed
- Improved SDK installer. It automatically creates directories as needed, configures node modules, and prints out friendly error messages.
- [Better diffing in CLI output, especially for Lambdas \#454](https://github.com/pulumi/pulumi/issues/454)
- [`main` does not set working dir correctly for Lambda zip #667](https://github.com/pulumi/pulumi/issues/667)
- [Better error when invalid access token is used in `pulumi login` #640](https://github.com/pulumi/pulumi/issues/640)
- [Eliminate the top-level Stack from all URNs #647](https://github.com/pulumi/pulumi/issues/647)
- Service API for Encrypting and Decrypting secrets
- [Make CLI resilient to network flakiness #763](https://github.com/pulumi/pulumi/issues/763)
- Support --since and --resource on `pulumi logs` when targeting the service
- [Pulumi unable to serialize non-integers #694](https://github.com/pulumi/pulumi/issues/694)
- [Stop buffering CLI output #660](https://github.com/pulumi/pulumi/issues/660)
