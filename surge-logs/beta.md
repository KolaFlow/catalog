# Surge Beta 更新留档

> 由 [.github/workflows/surge-beta.yml](../.github/workflows/surge-beta.yml) 每日自动维护；只追加官方频道
> [@SurgeTestFlightFeed](https://t.me/SurgeTestFlightFeed) 的原文，不修改模块规则。

<!-- surge-beta-last-seen: 493 -->

## SurgeTestFlightFeed/463 · 2026-11-17

**Profile Validation Service: Documentation Now Available**

- The profile validation service (beta) at https://services.nssurge.com now has a page in the manual.
- It covers:
- Both request formats: a raw profile or JSON.
- The response format and status codes.
- The new /v1/version endpoint, which shows the Surge version the parser is built from.
- What the service does and doesn’t check. For example, it doesn’t resolve #!include files or download remote rule sets.
- https://manual.nssurge.com/tools/profile-validation.html
- At the same time, the style of the online manual has also been updated to match the latest official website design.

## SurgeTestFlightFeed/464 · 2026-11-19

**Surge iOS 6 is now available on the App Store, alongside Surge Mac 6.12 and Surge tvOS 6.0.**

- Surge iOS 6 is a free update with a huge number of improvements to the interface and the core engine. Only a few new features need an active update subscription: the new Home screen, Profile History, and the MCP server.
- Rebuilt for iOS 26, Surge iOS 6 redraws nearly every screen in the app and runs the same engine as Surge Mac on your iPhone and iPad.
- What's new:
- A new Home screen. Slide the first card to start Surge, then see live traffic, network health, usage, and quick controls on one dashboard. You choose which cards appear and in what order.
- Designed for iOS 26. Configure sorts its settings into categories you can swipe between, policy group cards expand in place, and menus open right where you tap.
- A faster request list. Every row has a site icon and its status in its own color, image responses show a thumbnail, and filters sit right above the list. Touch and hold a filter to invert it.
- Profile History. Every save is a version: see what changed before you save, compare any two versions, and roll back in one tap. The text editor checks each line as you type.
- Two panes when there's room. On wider screens, the dashboard stays next to your settings.
- An MCP server for AI agents. Turn on the MCP endpoint, and agents like Claude Code get the same control as surge-cli, even over Surge on another device. MCP apps on the iPhone itself, such as FlowDown and Minis, can drive Surge directly.
- A stronger engine, shared with Surge Mac 6.12:
- – More proxy protocols and transports, plus share-link import for every supported protocol
- – Much less memory with large profiles and thousands of proxies
- – A server that stops answering is replaced within seconds
- – Offer your device to your tailnet as a Tailscale exit node or subnet router
- – Accept incoming WireGuard peers
- – Adaptive QUIC blocking that keeps QUIC-only apps working
- – Bring your own certificates for MITM
- Every engine change is tested automatically against the official client of each proxy protocol.
- Plus a redesigned Remote Dashboard, a new News page, and many more improvements and fixes.
- Surge Mac 6.12 ships the same engine, so everything above under the engine applies on the Mac as well. Update from the app, or download it from nssurge.com.
- Surge tvOS 6.0 brings the new engine to Apple TV, with a redesigned start screen showing live activity, recent events, and Surge Ponte status, plus quick access to the outbound mode, policy groups, and external resources. The profile and log viewers are rebuilt too. After updating, set up your Apple TV again from Surge iOS 6.
- Surge iOS 6: https://nssurge.com/surge-ios-6
- Full release notes: https://nssurge.com/surge-ios-6/release-notes
- Surge Mac release notes: https://nssurge.com/support/mac/release-notes
- Download on the App Store: https://apps.apple.com/app/id1442620678

## SurgeTestFlightFeed/465 · 2026-11-19

**Beta Updates**

**Engine**

- Smart Group improvements
- Steadier exits: a site stays on the policy it is using unless another one is clearly faster, and connections opened to a new site at the same moment use the same policy.
- Dead policies are bypassed sooner: once a backup connection has taken over from a policy that could not connect, the site moves to the working policy instead of waiting for the dead one on every new connection.
- Slow transfers are noticed: besides latency, Surge now measures how long the first megabyte of a response takes. When a policy keeps delivering a site much more slowly than before, new connections to that site use another policy.
- More accurate scoring: connections closed before the client sent anything, such as browser preconnections, no longer count as failures.
- No configuration changes are needed.
- TLS
- New client-fingerprint parameter makes TLS-over-TCP proxies (HTTPS, SOCKS5-TLS, HTTP/2, Trust Tunnel, Trojan, AnyTLS, and VMess and VLESS with TLS or REALITY) send the ClientHello of a real client: apple-26 (Safari and apps on iOS and macOS 26), chromium-155 (Chrome), auto (the default, currently apple-26) or none (the previous plain ClientHello). Without alpn, these connections now offer HTTP/2 and HTTP/1.1 like a browser. Share links map uTLS fingerprint names to these values.
- New ech-config parameter enables Encrypted Client Hello for TLS- and QUIC-based proxies with the ECHConfigList you provide, so the real SNI is hidden. An unusable config fails the connection instead of falling back to a cleartext ClientHello, and when the server rejects ECH, the error includes the server's retry configs so you can update ech-config. ECH cannot be combined with REALITY.
- Fixes
- Fixed client-cert being ignored by MASQUE over HTTP/3, Hysteria2 and TUIC, which made servers that require a client certificate reject the connection.
- Fixed a URL #!include file without a FINAL rule being rejected on its first download, although the including profile has one.
- Fixed parameter values with leading or trailing spaces, such as external-policy-name-prefix="[Hello] ", losing those spaces when Surge rewrote the profile.
- Fixed a working connection sometimes being closed after a leftover setup retry failed. This also broke DNS-over-TLS, Tailscale and HTTPS proxy tests that used an underlying proxy.
- Fixed smart groups counting browser preconnections that never sent data as failures of a policy.
- Fixed packet loss no longer counting in a smart group policy's score after a connection sent no packets.

**Mac**

- The proxy editor has new Client Fingerprint and ECH Configuration options.
- Fixed clicking the menu bar icon doing nothing while another app was in full screen and a Surge window was on another Space.

**iOS**

- The proxy editor has new Client Fingerprint and ECH Configuration options.
- Fixed hybrid sending encrypted DNS queries directly over cellular, bypassing the route chosen by the rules, when encrypted-dns-follow-outbound-mode is enabled.
- Fixed the Face ID overlay flashing white over the launch screen in Dark Mode.

## SurgeTestFlightFeed/466 · 2026-11-19

**Beta Update - TLS Client Fingerprint**

- Proxies over TLS can now reproduce the TLS ClientHello of a real client, with the new client-fingerprint parameter:
- apple-26: Apple's system TLS stack, as sent by Safari and by apps using NSURLSession: iOS 26–27, macOS 26–27, Safari 26–27
- chromium-155: Chrome 155–158 and the browsers built on Chromium
- auto (default): The recommended fingerprint, currently apple-26
- Proxy = trojan, example.com, 443, password=pwd, client-fingerprint=chromium-155
- It applies to HTTPS, SOCKS5-TLS, HTTP/2 CONNECT, Trust Tunnel, Trojan, AnyTLS, and VMess/VLESS with TLS or REALITY. The fp value of a share link is converted automatically. Since auto is the default, every TLS proxy now looks like Apple's system traffic out of the box; use none to keep the old behavior.
- Surge's TLS is built on BoringSSL, the same library Chrome uses, and Apple's TLS stack runs on its own fork of it. The fingerprints therefore come from the library itself rather than from a template: GREASE values, extension order and ECH GREASE are generated the same way as in the original clients, and the rest of the handshake follows the same code.

## SurgeTestFlightFeed/467 · 2026-11-23

**Beta Updates**

**Engine**

- The ecn parameter now also applies to TCP proxies on macOS 15 and later and iOS 18 and later: ecn=true or ecn=false turns ECN on or off for the connection to the server, and Auto leaves it to the system.
- Fixed connections that closed normally being listed as failed with "Reset by client" or "Reset by remote" since 6.12.0.
- Fixed MITM HTTP/2 requests to a host waiting forever with "Wait previous connection setup completed" after a server accepted a connection but never answered the TLS handshake; the setup now times out.
- Fixed installing a profile from a URL failing with a parse error when the profile uses #!include.
- Fixed a runaway script on the WebView engine leaving later scripts stuck; timed-out scripts are now fully stopped.
- Fixed exceptions in WebView scripts, including syntax errors and exceptions in timer and $httpClient callbacks, not stopping the script as on JavaScriptCore; the reported line numbers now refer to your script.
- Fixed $httpClient sending a TypedArray request body as JSON instead of bytes on JavaScriptCore.
- Fixed console.log printing arrays and errors poorly.
- Fixed setTimeout without a delay or with extra arguments.
- $persistentStore now stores non-string values as JSON on both script engines.
- WebView scripts now stop when more than 64 timers are pending, as on JavaScriptCore.
- WebView scripts that handle large $httpClient bodies, $persistentStore data or $utils.ungzip use much less memory.
- Fixed license activation timing out on some networks.

**Mac**

- User-space TCP networking stack
- On macOS 15 or later, outgoing TCP connections, both DIRECT and to proxy servers, now use Network.framework, Apple's modern user-space networking stack, instead of BSD sockets. Data waiting to be relayed no longer sits in the kernel's shared network buffers, so heavy multi-connection traffic, such as a speed test from a device using Surge as its gateway, can no longer exhaust them and cause macOS to forcibly stop Surge.
- Because the TCP buffers of these connections now live in Surge's own process rather than in the kernel, Activity Monitor attributes that memory to Surge. Surge's memory usage may therefore appear higher than before, but the system's total memory usage has not changed; the same memory is simply counted under Surge instead of the kernel.
- The ECN option in the proxy editor is now an Auto / On / Off choice and is available for TCP proxies on macOS 15 and later. Fixed Auto showing as on and any click writing an explicit ecn.
- Fixed updates failing to install with a timeout, for example while a macOS update was pending.

## SurgeTestFlightFeed/468 · 2026-11-23

**Surge iOS**

- Linked Profiles work as on Mac: installing a managed profile from a URL asks which sections stay synchronized (Rule, Proxy and Proxy Group by default) and copies the rest into an editable profile, with Fully Managed Mode as the alternative.
- Editing a managed or Team profile, in an editor or with a quick action, offers to convert it into a linked profile in place, and the editor keeps saving to the converted profile.
- Create Linked Profile now starts from a copy of the whole profile, is available on every profile row and links to the manual.
- Quick actions that would change a read-only section of a linked profile are now refused instead of being dropped silently on save.
- Logbook rows now look like the request list, with a colored status dot, neutral script-type badges and the record's details. An empty list or a search without results shows the system's empty state.
- The ECN option in the proxy editor is now an Auto / On / Off menu and is available for TCP proxies on iOS 18 and later. Fixed Auto showing as on and any change writing an explicit ecn.
- The policy group member picker now uses the inset grouped style.
- Fixed the Sapphire logo appearing oversized on the Home tab.

## SurgeTestFlightFeed/469 · 2026-11-24

**Beta Updates**

**Engine**

- Fixed requests to a Tailscale or WireGuard peer on a port that refuses connections waiting out the setup timeout (20 seconds for Tailscale) and then failing with 503. They now fail right away with "Connection refused". With prefer-ipv6, this affected every request to a peer service that listens only on IPv4.
- Tailscale now warns when a DNS server, such as dns-server, a resolver from the tailnet or a Split DNS nameserver, cannot be reached through any peer, subnet route or selected exit node. Previously, queries to such a server only timed out after 5 seconds. The warning names the unreachable servers and goes away once they become reachable.

**Mac**

- New include-children option for PROCESS-NAME rules, also available in the rule editor: the rule also matches requests made on an app's behalf, such as child processes the app launches (even from executables outside its bundle) and system services working for it, such as WebKit Networking. Shared system daemons such as nsurlsessiond are not attributed to an app.
- Outgoing TCP connections use BSD sockets again instead of Network.framework, which limited each connection's receive buffer to about 7 MB and could halve single-connection download speed on high-latency paths. Heavy multi-connection traffic still can't exhaust the kernel's network buffers: when a client reads more slowly than the server sends, Surge now limits how much data waits in the kernel. Activity Monitor no longer counts that TCP buffer memory under Surge.
- Fixed a crash when opening the proxy editor.

**iOS**

- Fixed black notches on the policy group cards below an expanded card in the card style.

## SurgeTestFlightFeed/470 · 2026-11-25

**Beta Updates**

**Engine**

- [Map Local] rules whose data is a remote file now support update-interval, like RULE-SET: 0 keeps the 24-hour default and a negative value disables automatic updates. Previously the file always refreshed every 24 hours and the option was dropped when the rule was saved. Both editors offer the interval for remote files.
- Fixed script-update-interval=-1 (Disable in the iOS script editor) no longer stopping remote script updates.

**Mac**

- Ruleset entries in inline and local file rulesets now have an editable comment, and the ruleset content table has a Comment column.

**iOS**

- Fixed Wi-Fi Access (LAN proxy, external controller and HTTP API) staying on an old address until it was toggled, after the Wi-Fi address changed, such as with a new DHCP lease on the same network or when Wi-Fi is not the primary interface.
- Fixed Personal Hotspot Access not noticing the hotspot turning on or off until another network change.
- Opening a saved capture session is now instant: the newest 300 requests show right away and the rest load in the background, instead of a large session freezing the app for seconds. Album mode and export become available once the whole session has loaded.
- Ruleset entries in inline and local file rulesets now have an editable comment.
- When the VPN stops, the logbook and the stop notification now name the reason. When another VPN takes over, the logbook and notification now say so in all cases, not only some.
- Fixed uploaded logs often missing the diagnostic report, or including a stale one from an earlier upload.
- Fixed hiding the Network card on the start tab also removing the outbound mode control from the remote control page for another device, such as an Apple TV. The card arrangement now applies only to this device's start tab.
- The regex fields of the Map Local, URL, Header and Body Rewrite editors now use a keyboard with a space bar, and Body Rewrite's regex and replacement fields accept text in any language.
- Fixed the last lines of the full-screen field editor being hidden under the keyboard. It now also keeps the field's smart quote, dash and spell-checking settings.
- Fixed a vertical scroll on the Profile and Modules pages sometimes being taken as a category swipe, so the list did not scroll until the finger was lifted.
- Fixed a policy group icon sometimes being replaced by an oversized remote image on first load.
- Fixed picking an encoding in the text viewer not closing the picker or updating its check mark.

## SurgeTestFlightFeed/471 · 2026-11-26

**Beta Updates**

**Engine**

- WireGuard sections can now take their private key from the keystore with private-key-keystore-name instead of writing private-key inline. The key stays in the device's keychain and out of the profile, so a profile synced across devices can use a different key on each one. The Mac and iOS Keystore screens can add a WireGuard private key and show its public key, and the WireGuard editors can pick it. If the key can't be read, for example before the device is first unlocked, the error names the keystore item and the policy tries again on its next connection or test.
- New listen-port option for Tailscale sections, also available in the Mac and iOS editors: Surge's direct UDP connections use this port instead of a random one, so a router without UPnP can keep a fixed port forwarding rule for them. If the port can't be used, Surge falls back to a random port and shows a warning.
- Fixed connections to Tailscale App Connector domains, especially domains whose IP addresses change often, timing out because their DNS queries never reached the connector.
- Fixed DNS queries to resolvers sent by the Tailscale control server that no tailnet route covers, such as the public ts.net resolvers, always timing out. They now go through the regular network, as with the official client. Your own dns-server still goes through the tunnel.
- Fixed the smart group upgrade converting a url-test or load-balance group that lists a built-in policy such as REJECT, which made the profile fail to activate. Such groups now keep their type, and the upgrade is no longer offered when no group can be converted.

**iOS**

- The Modules page again shows each category on its own collapsible card by default, headed by its title and the number of enabled modules. Tap the header to fold or unfold the card; folded categories are remembered. The category bar is still available under Show Categories As in the More menu.
- Events, network diagnostics and Ponte diagnostics now follow the language chosen for Surge in Settings, instead of the system language.
- Fixed the full-size policy group cards overflowing under the vertical status bar on iPhone Duo.

## SurgeTestFlightFeed/472 · 2026-11-26

**About the "Security update available" notice in the Tailscale admin console**

- Some users have noticed that the Tailscale admin console marks their Surge device with "Security update available" and recommends updating to Tailscale 1.104.7.
- This notice does not apply to Surge. Surge's Tailscale support is an independent implementation of the protocol that contains zero code from the official Tailscale client. A security issue fixed in a Tailscale client release is an issue in code that Surge does not ship.
- The version shown in the admin console, such as 1.104.1-Surge-iOS-6.0.1-4037, is not the version of any code running in Surge. Surge reports an official-style version number only for compatibility: the Tailscale control plane decides which capabilities to hand out based on the client version, and without a recognized one it treats the device as an outdated client and withholds them. The admin console then compares that number with the latest official release, which is what triggers the notice.
- The latest beta version now reports 1.104.7, so the notice no longer appears after updating. It may appear again whenever Tailscale publishes a new release, and it is safe to ignore.

## SurgeTestFlightFeed/473 · 2026-11-30

**Beta Updates**

**Engine**

- New Web Dashboard: the dashboard served at /web/ by the HTTP API is rewritten from scratch and replaces yasd. It covers policies, requests, traffic, HTTP capture, rules (with editing), DNS, modules, scripts, profile, external resources, devices and settings. New HTTP API endpoint GET /v1/traffic/speed returns the current speed and its last minute. The profile section endpoints of the HTTP API now also work on iOS and tvOS.
- The log level, log file size limit, CPU and memory debug options and Ponte debug notifications are now settings of each device, not of the profile, so a synced, shared or managed profile no longer applies them to every device. The loglevel, log-file-size-limit, debug-cpu-usage and debug-memory-usage profile keys are ignored and removed when the profile is saved. Set them in the new Diagnostic Settings tab in Settings on Mac or the Diagnostic page under More on iOS, with surge-cli diagnostic-setting, GET/POST /v1/diagnostic-settings in the HTTP API, or the MCP tools. A log level changed with set-log-level is now kept, and invalid levels are rejected.
- New magic-dns-short-name option for Tailscale policies, also a MagicDNS Short Names switch in the Mac and iOS editors: bare node names such as nas resolve and route through the tailnet, not only full MagicDNS names. It is off by default, because a node's name would take over the same bare name on your LAN.
- Newly generated MitM CAs now use an ECDSA P-256 key instead of RSA-2048 and are named "Surge Generated CA <ID> (ECDSA P-256)". Host certificates use the same key type as the CA, so existing RSA CAs work as before.
- Keystore items can now be exported as files, with a save panel on Mac and the share sheet on iOS. The PKCS #12 passphrase is shown.
- Fixed generating or importing a MitM CA leaving the old CA in use when the profile referenced a keystore CA with ca-keystore-name.
- SSH policies now prefer the post-quantum hybrid key exchange mlkem768x25519-sha256 (the OpenSSH 10 default), and fall back to curve25519-sha256 for servers that don't support it.
- WireGuard and Tailscale TCP connections now recover from packet loss more quickly, so uploads on lossy or high-latency paths are faster and less likely to stall.
- Fixed crash loops with WireGuard and Tailscale policies, for example plain HTTP through a Tailscale exit node, when a server answered with a very small TCP window.
- Fixed HTTP/2-based proxy connections (XHTTP over HTTP/2, VLESS gRPC, TrustTunnel and HTTP/2 CONNECT) slowing down and eventually stalling after streams were cancelled, or after one stream stopped reading. When the server shuts down gracefully, open streams now finish instead of being cut off at once.
- Fixed a crash with XHTTP stream-one when a TLS session tunnelled through it closed.
- Fixed a request still being sent upstream after its HTTP/2 client connection closed while rules were being evaluated.
- The latency test of a DEVICE policy now pings the device over the same LAN or Internet path a connection would use, so the result can be compared with WireGuard and Tailscale latency. Previously it set up a full Ponte connection and made an HTTP request.
- When a #!include URL has not been downloaded yet, the error now names the URL and says how to download it, instead of just "Linked profile not ready".
- Large remote icons, such as policy group icons from big icon sets, are now scaled down when they are loaded and cached, and only a few are downloaded from each host at a time. This fixes the icon picker lagging and crashing with large icon sets. Animated images keep their animation on Mac.

**Mac**


## SurgeTestFlightFeed/474 · 2026-11-30

**Beta Updates**

**Engine**

- New Web Dashboard: the dashboard served at /web/ by the HTTP API is rewritten from scratch and replaces yasd. It covers policies, requests, traffic, HTTP capture, rules (with editing), DNS, modules, scripts, profile, external resources, devices and settings. New HTTP API endpoint GET /v1/traffic/speed returns the current speed and its last minute. The profile section endpoints of the HTTP API now also work on iOS and tvOS.
- The log level, log file size limit, CPU and memory debug options and Ponte debug notifications are now settings of each device, not of the profile, so a synced, shared or managed profile no longer applies them to every device. The loglevel, log-file-size-limit, debug-cpu-usage and debug-memory-usage profile keys are ignored and removed when the profile is saved. Set them in the new Diagnostic Settings tab in Settings on Mac or the Diagnostic page under More on iOS, with surge-cli diagnostic-setting, GET/POST /v1/diagnostic-settings in the HTTP API, or the MCP tools. A log level changed with set-log-level is now kept, and invalid levels are rejected.
- New magic-dns-short-name option for Tailscale policies, also a MagicDNS Short Names switch in the Mac and iOS editors: bare node names such as nas resolve and route through the tailnet, not only full MagicDNS names. It is off by default, because a node's name would take over the same bare name on your LAN.
- Newly generated MitM CAs now use an ECDSA P-256 key instead of RSA-2048 and are named "Surge Generated CA <ID> (ECDSA P-256)". Host certificates use the same key type as the CA, so existing RSA CAs work as before.
- Keystore items can now be exported as files, with a save panel on Mac and the share sheet on iOS. The PKCS #12 passphrase is shown.
- Fixed generating or importing a MitM CA leaving the old CA in use when the profile referenced a keystore CA with ca-keystore-name.
- SSH policies now prefer the post-quantum hybrid key exchange mlkem768x25519-sha256 (the OpenSSH 10 default), and fall back to curve25519-sha256 for servers that don't support it.
- WireGuard and Tailscale TCP connections now recover from packet loss more quickly, so uploads on lossy or high-latency paths are faster and less likely to stall.
- Fixed crash loops with WireGuard and Tailscale policies, for example plain HTTP through a Tailscale exit node, when a server answered with a very small TCP window.
- Fixed HTTP/2-based proxy connections (XHTTP over HTTP/2, VLESS gRPC, TrustTunnel and HTTP/2 CONNECT) slowing down and eventually stalling after streams were cancelled, or after one stream stopped reading. When the server shuts down gracefully, open streams now finish instead of being cut off at once.
- Fixed a crash with XHTTP stream-one when a TLS session tunnelled through it closed.
- Fixed a request still being sent upstream after its HTTP/2 client connection closed while rules were being evaluated.
- The latency test of a DEVICE policy now pings the device over the same LAN or Internet path a connection would use, so the result can be compared with WireGuard and Tailscale latency. Previously it set up a full Ponte connection and made an HTTP request.
- When a #!include URL has not been downloaded yet, the error now names the URL and says how to download it, instead of just "Linked profile not ready".
- Large remote icons, such as policy group icons from big icon sets, are now scaled down when they are loaded and cached, and only a few are downloaded from each host at a time. This fixes the icon picker lagging and crashing with large icon sets. Animated images keep their animation on Mac.

**Mac**


## SurgeTestFlightFeed/475 · 2026-11-30

**• Rule sheets now have a Fields / Text switch for editing a rule as it is written in the profile, with parse errors shown before saving. Rules with no field editor, such as SCRIPT, SRC-PORT and MAC-ADDRESS, and rules whose policy is not in the policy menu, such as REJECT-DROP, now open as text instead of ignoring the double click or replacing the policy.**

****

- Fixed editing a disabled logical rule or ruleset in the rule sheet enabling it again.
- Fixed the rule sheet's options being cut off by the button bar. The sheet now sizes to its content.
- Gateway mode: IPv6 RA takeover no longer needs Surge's DHCP server. Without DHCP, choose devices with "Take Over IPv6 via RA" and set their IPv4 router by hand. Takeover of all devices still needs DHCP.
- Fixed turning off IPv6 RA Override leaving Surge as the IPv6 default router and DNS server of taken-over devices until Surge restarted. Those devices are now told to stop using it right away.
- Fixed apps that only ask for IPv4 addresses, such as Steam and WeGame, getting no address on dual-stack devices taken over with IPv6 RA. Surge's DNS server now answers IPv4 address queries with a virtual IP even when they arrive over IPv6.
- A WireGuard policy whose peer has keepalive set now connects when the profile loads, so its first request no longer waits for the handshake. This doesn't apply when the policy goes through an underlying proxy or shares its private key with another WireGuard section, and an unreachable peer is not retried in the background.
- Idle outgoing TCP connections, such as SSH sessions and long polls, no longer drop after a few seconds without network, for example during Wi-Fi roaming or after waking from sleep. A dead server is still detected after about two minutes.
- "Move MitM CA to Keychain" on the Keystore page moves a CA stored in the profile into a keychain item.
- Fixed the MitM page showing the CA as not trusted after Install to System until Surge was restarted.
- Fixed the buttons of the keystore sheet opened from the MitM page not working.
- Failures to generate a CA or to add a keystore item to the keychain are now reported.
- When the release notes in the update window fail to load, the window now shows the error and a Try Again link instead of a blank area.

**iOS**

- Battery diagnostics: a new switch in More > Diagnostic records what Surge does in the background. It is off by default and turns itself off after 7 days. The new Battery Usage page explains them: Surge's CPU energy, the device's standby figures, what woke the device and Surge's background tasks. Scripts are listed as scheduled, triggered by traffic or other, with their runs, total run time and timeouts.
- Icons are now the same for the same feature across the app, its widgets and Surge tvOS, including external resources, scripting, Rewrite, MitM, Kill, Replay, Add Rule and Latency Benchmark.
- Fixed edits from MCP and the controller being refused with "more than 200 files and folders" when iCloud Drive was on and Surge was started from the VPN settings or On Demand, or was already running when iCloud Drive was turned on.
- Fixed SSID suspend ending when iOS briefly failed to report the current Wi-Fi network, so Surge stayed active until the network changed again, for example when cellular data was toggled.
- Fixed a profile that only uses a #!include URL being shown as a managed profile, with Update Now failing with "(null)". It is now shown as a linked profile.
- Fixed a module category's card looking broken while it folds or unfolds.
- Fixed the category bar on the policy group card pages scrolling back to the start after switching categories, which hid the selected category.

**tvOS**

- Icons now match Surge iOS, including external resources on the start page, MitM and Rewrite.
- Sync other improvements from iOS.

## SurgeTestFlightFeed/476 · 2026-12-01

**Beta Updates**

**Engine**

- Fixed DNS-over-HTTP/3 servers stopping answering after Surge had been running for a while: once enough lookups added up, every later query hung.
- Fixed XHTTP over HTTP/3 sometimes losing the end of a response. Also fixed VLESS Encryption connections all failing with "Read stream EOF" after the server rejected a stale 0-RTT ticket. Surge now discards the ticket and connects again.
- TLS now also offers the P-384 and P-521 key exchange groups by default, matching Chromium and Apple. This fixes MitM failing with a handshake error on sites that accept only one of these curves, even though the app could connect to them directly. TLS 1.3 connections are unchanged.
- Fixed a crash with HTTP/2 connections, such as TrustTunnel and HTTP/2 CONNECT proxies, when the connection dropped while data was being sent.
- Traffic through a plain alias of DIRECT, such as On = direct, is now counted as DIRECT traffic in the traffic statistics, such as the iOS home usage card. Before, it was counted as proxy traffic. The request list still shows the alias name.

**iOS**

- Fixed the app sometimes hanging at launch or when returning to the foreground.

## SurgeTestFlightFeed/478 · 2026-12-03

**This issue still exists in iOS 27.3 beta 3. According to our analysis, the cause is that the Network Extension management process nesessionmanager was terminated by the system because it exceeded its own memory limit, which also caused NE-type apps to be terminated by the system along with it.**

- During testing, we found that users who encountered this issue all had multiple VPN profiles installed at the same time. After deleting the extra profiles and keeping only Surge, the issue was effectively mitigated.
- A report of this issue has been sent to Apple, awaiting confirmation and a fix. You can also try taking the above measures to temporarily resolve this issue.

## SurgeTestFlightFeed/479 · 2026-12-04

**Beta Updates**

**Engine**

- VLESS proxies with REALITY can now verify the server's ML-DSA-65 handshake signature with the new reality-mldsa65-verify parameter. When it is set, a missing or mismatched signature fails the connection. Share links map pqv to it, and the Mac and iOS proxy editors offer it as ML-DSA-65 Public Key.
- TLS now also offers the P-384 and P-521 key exchange groups by default, matching Chromium and Apple. This fixes MitM failing with a handshake error on sites that accept only one of these curves, even though the app itself could connect to them directly. TLS 1.3 connections are unchanged.
- A test-timeout set on a policy or in [General] now also extends the QUIC handshake timeout of Hysteria 2 and other QUIC-based proxies, so they connect on lossy networks where the server answers late. Previously, the handshake always gave up after 3 seconds. Without an explicit test-timeout, the timeout stays at 3 seconds.
- MTProto proxy connections that were left idle across a system sleep are now reset after wake, so Telegram reconnects right away and no longer waits on a connection whose upstream is gone.
- Fixed DNS-over-HTTP/3 servers stopping answering after Surge had been running for a while. Once enough lookups added up, every later query hung.
- Fixed XHTTP over HTTP/3 sometimes losing the end of a response. Also fixed all VLESS Encryption connections failing with "Read stream EOF" after the server rejected a stale 0-RTT ticket. Surge now discards the ticket and connects again.
- Fixed a crash with HTTP/2 connections, such as TrustTunnel and HTTP/2 CONNECT proxies, when the connection dropped while data was being sent.
- Fixed a rule set that could not be loaded raising its warning on every request. With hundreds of rule sets not yet downloaded, this froze Surge Mac for over a minute, used gigabytes of memory, and the resource download never progressed. Each rule set now reports the failure once.
- Fixed the Vector server dropping UDP packets sent to the client's default UDP host when the client set that host as an IP address.
- Traffic through a plain alias of DIRECT, such as On = direct, is now counted as DIRECT traffic in the traffic statistics, such as the iOS home usage card. Previously, it was counted as proxy traffic. The request list still shows the alias name.

**Mac**

- The "Add Rule for Current Webpage" menu item now appears for any browser that can report its current tab's URL to AppleScript, such as Yab. It no longer appears for apps that cannot provide a URL, such as DB Browser for SQLite. Checking a browser never asks for automation permission. Also fixed Safari Technology Preview not giving its URL.
- Fixed the update window showing a blank release notes area when Check for Updates found that Surge was already up to date.

**iOS**

- Tailscale peers now show a status dot: green when reachable, orange when connected through DERP and grey when offline. An online peer without a tunnel yet now shows "Online" instead of "Not Used".
- The Explore Surge and Surge on Other Devices cards on the Home screen, shown while Surge is stopped, now have a Hide option. What they open is also available in More.
- Filters in Recent Requests can now be reordered: long-press a filter and drag it along the bar. The new order is saved.
- Fixed the external controller, HTTP API and Wi-Fi Access staying on an outdated Wi-Fi address, or on none at all, after Surge suspended on a network, for example when joining a suspended Wi-Fi network from cellular.
- Fixed the app sometimes hanging at launch or when returning to the foreground.

## SurgeTestFlightFeed/480 · 2026-12-07

**Beta Updates**

**Engine**

- TrustTunnel proxies have a new client-random-prefix parameter, written as client-random-prefix=<hex>[/<mask>], for servers that admit clients by a client random prefix. The TLS client random starts with that prefix in every bit the mask sets, over both HTTP/2 and HTTP/3. TrustTunnel share links with a client random prefix now import instead of being rejected. It cannot be combined with client-random-auth-key; when a share link has both, the auth key is kept. The Mac and iOS proxy editors offer the field, and sanitized profiles mask the prefix.
- Copy Proxy Line, in a proxy's right-click menu on Mac and its touch-and-hold menu in the iOS policy group list, copies the proxy's profile line with its credentials. Surge can import that line as a share link, or you can paste it into another profile's [Proxy] section. It is offered only for proxies in your own profile, not a managed or enterprise one. It is not offered for WireGuard, Tailscale, external program and Ponte device proxies, or for proxies that use a keystore item.
- [Proxy] and [Proxy Group] sections that mix their own lines with #!include now stay editable when every included file is local and writable. An edited entry is saved back to the file it came from, new entries go to the main profile, and comments stay with their own file.
- Idle QUIC connections forwarded through the virtual network interface are now kept for 180 seconds instead of 60. This fixes stalls when an app such as one using Apple's QUIC stack resumes a quiet connection to a server that routes by address and port.
- Fixed a closed port on a Tailscale or WireGuard peer being reported as "Proxy encountered a fatal error: Connection refused", with a notification and the policy marked as failed, even though the tunnel was working. The request still fails at once.
- Fixed testing this device's own DEVICE policy failing with "Can't start Ponte to self device". It now counts as reachable, so url-test and fallback groups no longer treat it as down.
- Fixed the latency test dropping the query string from a test-url or proxy-test-url and decoding percent-escapes in its path. The Host header now also includes a port written in the URL, and IPv6 addresses are put in brackets.

**Mac**


## SurgeTestFlightFeed/481 · 2026-12-07

**• A policy group tile's menu now has Show All Policies, which opens a window that lists every policy of the group as tiles, including the policies of an external group (policy-path), which never appeared on the Proxy page. In the window you can filter by name, test all the policies shown, and open Diagnostics for a proxy. It stays responsive with thousands of policies. Opening Proxy Diagnostics from a tile now selects that policy.**

****

- The External Resource list's right-click menu adds View Content, which opens the file in a read-only, searchable window, and Reveal in Finder. Remote resources also offer Copy URL. Local resources now have a menu too.
- Local DNS Mapping settings can now map a domain to a DNS script, chosen from the profile's dns scripts, matching Surge iOS. Fixed editing an existing script mapping failing with an invalid value error.
- When the cached copy of an #!include URL is missing, a reload now downloads the linked profile again and applies it without a full restart that turned off Enhanced Mode and the system proxy. With auto-reload on, a deleted cache is downloaded again right away.
- When Surge is set up in a second user account on the same Mac, the activation window now explains how to export the license credential from the first account and offers an Import Credential… button.
- Surge Dashboard's request search now also matches the policy a rule targeted, so searching for a policy group's name finds its requests.
- When the DHCP server fails to start because another DHCP server, most often Internet Sharing, holds port 67, the alert now says so and where to turn it off.
- Fixed apps such as Infuse skipping the local network under VIF Lockdown, because macOS reported the loopback interface as the current network. Networks without IPv6 also no longer get IPv6 guard routes.
- Fixed Proxy Diagnostics keeping the previous proxies after an external group refreshed its subscription.
- Fixed cancelling a profile download leaving its window on screen. Updating a linked profile without a #!MANAGED-CONFIG line now explains why it cannot be updated instead of failing silently.
- Generated MitM CA certificates use RSA-2048 again. Imported ECDSA CAs are still supported.
- Fixed the What's New window keeping light-mode text colors in Dark Mode.

**iOS**

- Users who updated now see a What's New card on the Home screen while Surge is stopped. It replaces the Explore Surge card, and each item opens a detail page. New installations keep Explore Surge. You can hide the card from its menu.
- Recent Requests has a new Policy Group filter that shows only requests routed through the selected policy group.
- Editing a RULE-SET rule with a URL now offers View Rules, and a DOMAIN-SET rule offers View Domains, showing the downloaded copy in a searchable, read-only view.
- The DNS cache detail page now shows the region, with its flag, and the network (AS number and organization) of each resolved address.
- In Global Proxy mode, the Outbound Mode widget now shows the policy Global Proxy uses and updates when it changes.
- VoiceOver can now reach each module's More button, so you can update, edit or delete a module with VoiceOver on iOS 26.
- Fixed the proxy editor bringing up the system "Save Password?" prompt. The proxy password field now shows plain text.
- Fixed the external controller, HTTP API and Wi-Fi Access refusing connections from the LAN after Surge suspended for a Surge Gateway network.
- Fixed the policy group cards waiting about a second before paging after a card's menu closed, and a page sliding under a card's menu.
- Fixed a deleted row briefly reappearing while swiping to delete in Version History.
- Updating a linked profile without a #!MANAGED-CONFIG line now explains why it cannot be updated instead of showing an empty message.

## SurgeTestFlightFeed/482 · 2026-12-07

**How the recent elliptic curve cryptography (ECC) disclosures affect Surge.**

- Recent disclosures point to weaknesses in widely deployed 256-bit elliptic curves such as P-256 and Curve25519. ECC is used only for key exchange and signatures during the handshake, so the symmetric encryption that protects your data afterwards is not affected.
- TLS and QUIC: Surge uses the hybrid post-quantum key exchange X25519MLKEM768 by default. TLS has used it since Surge Mac 6.5.0 and Surge iOS 5.18.0, and QUIC since Surge Mac 6.11.0 and Surge iOS 6.0.1. The hybrid key exchange takes effect when the server also supports it, so keep your proxy server software up to date.
- SSH: The latest beta builds prefer the hybrid post-quantum key exchange mlkem768x25519-sha256, which requires OpenSSH 9.9 or later on the server.
- Snell, Shadowsocks, and Surge Ponte: Not affected. These protocols derive their keys from a pre-shared key or password and rely only on symmetric encryption.
- Full details: https://nssurge.com/blog/post-quantum-cryptography/

## SurgeTestFlightFeed/483 · 2026-12-08

**Beta Updates**

**Engine**

- Fixed a rule set matching nothing after a rule that uses its file was changed from DOMAIN-SET to RULE-SET, or the other way around, even after restarting or updating the set. The rule set is now indexed again for its new type, which also repairs rule sets already affected.
- Fixed saving a profile moving a comment, and every comment after it, to the end of its section. This could happen after turning a [General] option off and on in the same edit, with a key written twice, or around a removed option such as loglevel. Comments, section headings and blank lines now stay with their settings.
- Fixed a crash when a Ponte connection failed while it was being established.
- Fixed policy group icons from the built-in icon set staying blank when the icon cache could not be written, typically when the device was low on storage. Surge also no longer repeats the icon loading work every two seconds in that case.

**Mac**

- Fixed menus opened over another app's full screen Space being invisible on macOS 26/27. Clicking the menu bar icon, or the Policy and Rule Type pop-up buttons in Add Rule for Current Webpage over a full screen browser, appeared to do nothing while the main window was open. The fix covers every menu, including submenus and pop-up buttons.
- VoiceOver now announces the menu bar item as Surge, together with what the icon shows, such as the outbound mode or the network speeds. VO-Space acts as a left click and VO-Shift-M opens the menu. Top Clients entries are now announced with the name of the process or device instead of "Process".

**iOS**

- Cards hidden from the stopped Home screen (What's New, Explore Surge and Surge on Other Devices) can now be brought back from Customize Home, under Hidden While Stopped.
- Dropbox sync no longer stops after a failure. It retries, and it syncs again when the network connection comes back.
- Fixed Dropbox syncs started in the background timing out and showing up as Dropbox errors. Those syncs now wait until Surge returns to the foreground.
- Fixed files uploaded or removed while the iCloud account was changing being dropped, so that the next sync could treat a file as deleted in iCloud.

## SurgeTestFlightFeed/484 · 2026-12-09

**Beta Updates**

**Engine**

- WireGuard and Tailscale sections have a new peer-passthrough-ports option, a comma-separated list of ports and port ranges. When peer access is on, connections that peers make to these ports are handed to the system network stack unchanged and keep the peer's real address, as Surge already does for Apple Screen Sharing. Traffic this device sends from these ports to peers is handled the same way. This lets peers reach services that reject connections arriving from the loopback address. The listed ports apply to both TCP and UDP and replace the default Apple Screen Sharing ports (TCP 5900, UDP 5900-5909). The Mac and iOS policy editors offer the option as Passthrough Ports.
- Fixed requests to MitM hostnames hanging after a network change. Surge no longer reuses an upstream connection that has stopped responding: new requests open a fresh connection, and requests already in progress are allowed to finish.

**iOS**

- Optimized memory usage for huge scripts. Memory usage when executing huge scripts concurrently has now dropped significantly.

**Mac**

- You can now click the connectivity quality item in the menu bar menu to test again. The menu stays open and the new result appears in place.
- VoiceOver now reads the connectivity quality menu item with its current result: the round-trip time, Testing, or Down.
- Improved VoiceOver support. Entries on the More page are announced with their titles and descriptions instead of as unnamed buttons. In the settings panels, VoiceOver reads the name of each switch, pop-up button and text field. In the module list, each module is announced as a group named after the module, and its checkbox is announced with the module's name instead of "Enabled". VO-Shift-M opens a module's shortcut menu, and its commands are also in the VoiceOver Actions rotor.
- Fixed a Mac acting as a gateway no longer forwarding traffic for its LAN clients on macOS 14 when Enhanced Mode started with VIF Lockdown routes already in place, for example after an update relaunch. Updating the Surge Helper asks for an administrator password once.

**tvOS**

- The More menu on the main screen has a new Diagnostic Settings submenu with Log Level and Log File Size Limit, and the Play/Pause action sheet offers the same choices. You can now collect a verbose log from the Apple TV again. The settings are stored on the Apple TV, and a running engine applies them right away.

## SurgeTestFlightFeed/485 · 2026-12-10

**Beta Updates**

**Engine**

- Smart Group now treats all domains of Google (including its country domains and YouTube) as a single site, so they share one policy and change policy together. Sign-in, reCAPTCHA and YouTube playback no longer fail because requests in one session left through different policies.
- A dns-server in a Tailscale section is now queried through the tailnet only when a peer, a subnet route or the selected exit node covers it. Other servers are queried over the device's own network. Before, a public resolver timed out on a tailnet without an exit node. On a tailnet whose control plane does not override local DNS, you can now set public resolvers in dns-server to reach services on subnet routes by names that resolve to private addresses.
- When a Tailscale or WireGuard policy has no DNS server for a name, the error now points to dns-server instead of saying "No available upstream DNS server".
- dns-server = system in Tailscale and WireGuard sections never worked: every lookup failed with "Invalid DNS: system". The Mac and iOS policy editors no longer accept it, and profiles that contain it still load but ignore the entry. The unreachable-DNS warning now covers only App Connector DNS endpoints.
- MitM responds faster when a page opens many new hostnames at once. Host certificates now use P-256 keys under RSA CAs too, not only under EC CAs, which makes each MitM handshake cheaper. (Host certificates are only temporarily issued and used on MITM devices, so they are not subject to the recent ECC security threat.)
- Fixed Update All in the External Resources list reporting script-served resources, as failed even though each of them could be updated individually. Update All now downloads a few resources at a time, as automatic updates do, and resources waiting their turn show as updating. This applies to Mac, iOS and tvOS.

**Mac**

- When the installed Surge Helper is out of date but still meets the minimum version, Surge no longer shows a sheet over the main window at launch. The current helper keeps working, and the update is offered through a warning event and a banner in the menu bar menu, both with an Update button. Turning on VIF Lockdown with an outdated helper now asks you to update the helper first. Cancelling or failing the update keeps the previous helper and the system proxy in place.
- The DNS page of Surge Dashboard lists each resolved address on its own row, with its region (flag and country code) and network (AS number and organization). You can sort and search by region and network, and an answer's addresses stay together in the order the server returned them.
- Fixed Enhanced Mode staying off after waking up on a new Wi-Fi network, when the system refused to start it with "No network available". Surge now tries again at increasing intervals, from 1 up to 32 seconds.

**iOS**

- Improved VoiceOver on the Home screen cards. Each reading, row and footer is read as one element, and the round-trip times on the Network card are read aloud. Card titles are announced as headings, and on cards that open a page, the title is a button that opens it.
- Optimize the warm-up process of the script engine to improve response speed.
- Due to App Store policy, the reflect action in [IP Rewrite] has been removed; existing reflect lines are now ignored.

## SurgeTestFlightFeed/486 · 2026-12-11

**Beta Updates**

**Engine**

- Smart Group now groups connections made directly to IP addresses by the autonomous system (network) the address belongs to, so the servers of one service use the same policy. A connection failure affects only the address that failed, unless several addresses of the same network fail in a row through the same policy.
- When a proxy uses a Smart Group as its underlying-proxy and the selected member drops the connection during the proxy's handshake, the request is now retried through the member the group picks next, up to two times, instead of failing at once. This matters most for proxies that reuse connections, such as AnyTLS. The failure log for such a proxy also names the members involved.
- Reduced the memory scripts use on iOS. Four WebView scripts now run at once on iOS (two in low-memory mode), and fewer idle script pages are kept around. Scripts waiting for their turn may hold at most 16 MB of request and response bodies on iOS (128 MB on the Mac); beyond that, the script is skipped and the request or response continues unmodified, with a warning in the log. A burst of large responses no longer drives the Network Extension to the point where iOS terminates it, and bursts of many scripts finish faster.
- Fixed $argument, $request, $response and other script globals going stale in WebView scripts. A script that changed globalThis.$argument still read the original value, and assigning $argument directly threw an exception, so modules built on @nsnanocat/util, such as iRingo's WeatherKit, fell back to their defaults.
- Fixed traffic statistics saving over and over on a busy gateway, which could make Surge use tens of gigabytes of memory until the system terminated it.

**Mac**

- Each Smart group now has a Smart Decisions page: right-click the group on the Policy page and choose Show Smart Decisions. It shows how many connections the group routed, the policy each site uses with its response time, and a record of when a site was moved to another policy and why: a faster policy, a connection failure, a slow connection setup, or slow transfers. The same data is available with surge-cli dump smart-group-decisions.
- Surge and Surge Dashboard are now available in Japanese, Korean and Russian. The interface follows the system language, or the language selected for Surge in System Settings. Configuration keywords, policy and rule types and protocol names remain in English.
- More interface text is now translated instead of appearing in English, including several setting names, module diagnostics, the license links in the activation window and counts with correct plural forms. The mode buttons on the Activity page, the cards on the Overview and Rewrite pages, the AI Integration titles and the Server Certificates button now grow to show longer translations in full.
- Fixed Set as System Proxy turning off after restarting the engine or updating Surge with Enhanced Mode on, which could leave another app's proxy settings (such as Clash Verge's) in effect. Surge now keeps the system proxy in place during a restart, and turning the option off or quitting Surge clears only the settings Surge wrote instead of restoring older ones.
- Fixed turning the system proxy off leaving Surge's settings on other network services while another app held the primary one, turning it off during an engine restart being undone, and turning it on during a restart being ignored. The "changed by another process" warning no longer appears during a restart.

**iOS**


## SurgeTestFlightFeed/487 · 2026-12-11

**• Each Smart group now has a Smart Decisions page: touch and hold the group. It shows how many connections the group routed, the policy each site uses with its response time, and a record of when a site was moved to another policy and why: a faster policy, a connection failure, a slow connection setup, or slow transfers.**

- Surge is now available in Japanese, Korean and Russian. The interface follows the system language, or the language selected for Surge in Settings. Configuration keywords, policy and rule types and protocol names remain in English.
- More interface text is now translated instead of appearing in English, including the packet capture fields, several setting names, module diagnostics and the persistent store page, and counts now use correct plural forms.

## SurgeTestFlightFeed/488 · 2026-12-12

**Beta Updates**

**Engine**

- Surge devices no longer show "update available" in the Tailscale admin console. Surge now reports Tailscale 1.106.5. When connected to Tailscale's own coordination server, it also adopts the latest stable release the server announces, so the indicator clears without waiting for a Surge update. Other coordination servers, such as Headscale, keep the built-in version.
- A profile section made only of #!include lines naming two or more local files is now editable. Before, editing a policy group in such a [Proxy Group] failed with "Detached section ... is in a readonly file or managed profile". Each entry is written back to the file it came from, and new entries go to the main profile. This covers [Proxy], [Proxy Group] and line-based sections such as [Rule] and [Host]. Sections with a URL, enterprise or managed source, and key-value sections such as [General], stay read-only.
- Fixed DNS-over-HTTP/3 and DNS-over-QUIC queries hanging until the idle timeout when the connection became unusable right after its handshake, for example when the device slept. These queries now fail at once, and the next query opens a new connection.
- Fixed UDP that a WireGuard or Tailscale peer sends to this device (with peer access on) being dropped when a rule routed it to a Ponte device policy for this device.
- Fixed a WireGuard policy that uses underlying-proxy and has several peers continuing to open connections for the remaining peers after its first connection failed immediately, for example while the network was not yet ready.

**Mac**

- If Surge.app is moved, deleted or replaced while Surge is running, Surge now asks you to relaunch it from its new location, or to quit it when the app has been removed. Before, the rule editor could crash. Quitting from this prompt releases VIF Lockdown and restores the system network settings as usual.
- Fixed Surge crashing on macOS 12 and 13 as soon as a script ran on the WebView engine.
- Fixed a crash that could occur while Surge was shutting down.

**iOS**

- Smart Decisions is now available for a Smart group that is a member of another group, such as a select group: touch and hold it in the Policy Groups list.
- Fixed a custom card color chosen with Choose Color being lost when the color picker was closed with a swipe. The color is now applied as soon as you pick it, and the card preview updates while you choose.
- Fixed the Recent Requests Picture-in-Picture window cutting off its first and last lines when the system shows the window smaller than its content, as on iOS 27.

## SurgeTestFlightFeed/489 · 2026-12-15

**This issue has been confirmed to be fixed in the official release of iOS 27.3. (Users on the iOS 27.3 RC version need to update again to the official release version.)**


## SurgeTestFlightFeed/490 · 2026-12-15

**Surge Mac 6.13.0 is now officially released.**

- Introducing Smart Group 3.0, VIF Lockdown, a completely redesigned Web Dashboard, enhanced TLS capabilities, and substantial improvements across the Surge Engine.
- Smart Group 3.0
- Smart Group is now smarter, faster, and more reliable.
- Transfer speed is now considered alongside latency when selecting the optimal policy for each site.
- More stable policy selection with fewer unnecessary switches and faster failover.
- Unified policy selection across Google services, including YouTube, to prevent session inconsistencies.
- AS-based grouping for direct IP connections.
- Automatic retries for proxies using a Smart Group as their underlying proxy.
- A new Smart Decisions interface provides detailed insights into policy selection, response times, and the reasons behind policy switching.
- All existing Smart Groups are automatically upgraded. No configuration changes are required.
- VIF Lockdown (Beta)
- Prevent network traffic from bypassing Surge when Enhanced Mode is unexpectedly interrupted, including during crashes, software updates, or network extension failures.
- VIF Lockdown uses kernel-enforced reject routes that remain effective even when Surge is not running.
- Enable it in Settings → General → Network.
- Advanced TLS & Cryptography
- Native TLS client fingerprint emulation for Apple and Chromium clients.
- Encrypted Client Hello (ECH) support for TLS- and QUIC-based proxies, with no insecure fallback.
- Post-quantum ML-DSA-65 server authentication for VLESS REALITY.
- Post-quantum hybrid key exchange (ML-KEM-768 + X25519) for SSH proxies.
- Expanded TLS elliptic curve compatibility.
- Client random prefix support for TrustTunnel.
- Tailscale & WireGuard
- Configurable UDP listening port for Tailscale, enabling static port forwarding.
- MagicDNS short name support.
- Configurable peer passthrough ports with original peer IP preservation.
- Improved DNS routing and App Connector compatibility.
- Faster TCP loss recovery and better upload performance on lossy and high-latency networks.
- Secure WireGuard private key storage in the system Keychain through Surge Keystore.
- Proactive WireGuard handshakes for eligible peers with keepalive enabled.
- All-New Web Dashboard
- The built-in Web Dashboard has been completely rewritten, replacing yasd with a comprehensive web-based management interface.
- Manage policies, inspect requests, monitor traffic, capture HTTP traffic, edit rules, manage DNS, modules, scripts, profiles, external resources, devices, and settings directly from your browser.
- Also introduces a new real-time traffic speed API.
- MitM & Scripting
- Support for importing ECDSA MitM CAs.
- Faster MitM handshakes and lower computational overhead.
- Significantly reduced memory consumption for WebView scripts.
- Improved consistency between JavaScriptCore and WebView scripting engines.
- Improved script execution stability, concurrency, and resource management.
- Keystore export and easier migration of MitM CAs to the system Keychain.
- More Powerful Configuration & Management
- PROCESS-NAME rules can now match child processes and attributable system networking services with include-children.
- Direct text editing for rules, with real-time validation.
- Editable profile sections spanning multiple local #!include files.
- A new policy group browser that remains responsive with thousands of policies.
- Per-device diagnostic settings, independent of synced or shared profiles.
- IPv6 RA takeover without requiring Surge's DHCP server.
- Improved external resource management, proxy sharing, and DNS inspection.
- Expanded Language Support
- Surge Mac and Surge Dashboard are now available in Japanese, Korean, and Russian, alongside improved localization and VoiceOver accessibility.
- Performance & Reliability
- Extensive improvements and fixes across HTTP/2, HTTP/3, QUIC, XHTTP, VLESS, TrustTunnel, Ponte, Tailscale, WireGuard, encrypted DNS, scripting, and profile management.

## SurgeTestFlightFeed/491 · 2026-12-15

**This release also improves connection resilience during network changes, Wi-Fi roaming, and system sleep, while reducing memory consumption in demanding gateway deployments.**

- Surge Mac 6.13.0 represents a substantial step forward in intelligent traffic routing, network reliability, security, and observability.
- Full release note: https://nssurge.com/support/mac/release-notes

## SurgeTestFlightFeed/492 · 2026-12-15

**Surge iOS 6.1.0, which brings the same engine updates as Surge Mac 6.13.0, is still awaiting App Store review due to Apple's holiday review schedule.**


## SurgeTestFlightFeed/493 · 2026-12-16

**Looking Ahead to Surge Mac 7.0**

- As we prepare for Surge Mac 7.0 and enter the holiday season, we are taking a brief pause on beta builds.
- The Surge Mac 7.0 licensing model remains unchanged. As always, users with an active update subscription will receive the 7.0 upgrade at no additional cost. Moving forward, we are also accelerating our release cadence to deliver major versions more frequently.
- Enjoy the holidays, and stay tuned for what’s next.
