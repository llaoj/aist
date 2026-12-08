# Network Proxy & Intranet Bypass (HTTP / SOCKS5)

AIST's HTTP requests (login, `POST /v1/proxy/chat/completions`) and the local commands it runs both honor the standard proxy environment variables. A common setup: only a proxy can reach `aistrun.cc` (or the public internet), while the Kubernetes API server and intranet hosts must be reached directly.

> [!NOTE]
> The "you" in this example is an operator or developer on the office network: your workstation reaches the internet through an SSH jump host or proxy, and you hold a kubeconfig for the target cluster. **You do not need to be a cluster administrator** — what `kubectl` can do is decided by the RBAC bound to that kubeconfig, which may be read-only (`get` / `list`); `exec` and `port-forward` need permissions granted separately by a cluster admin. The proxy configuration only changes the traffic egress, not your role in the cluster.

## Principles

- Proxy variables only affect the shell that starts aist and its children. Remote commands run with `target=...` do not inherit the local proxy (SSH does not forward environment variables by default); configure the target host separately.
- `https_proxy` / `http_proxy` choose the egress; `NO_PROXY` is the exception list that keeps intranet and cluster endpoints direct.
- aist, kubectl and curl read the same variables but prefer different cases, so set both cases to the same value.

## Example: public egress via proxy, intranet direct

Assume a SOCKS5 proxy is already available at `127.0.0.1:1080` (how you run it is up to you — for example an `ssh -D` dynamic tunnel or a local rule-based proxy):

```bash
export https_proxy=socks5://127.0.0.1:1080
export http_proxy=socks5://127.0.0.1:1080
export NO_PROXY="localhost,127.0.0.1,::1,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,169.254.0.0/16,100.64.0.0/10,.svc,.cluster.local,.local"
export no_proxy="$NO_PROXY"

# Start aist in the same shell: it and its local commands inherit this environment
aist
```

- Only **public** traffic goes through the proxy; private ranges and cluster domains stay direct;
- proxy values accept `socks5://`, `socks5h://`, `http://`, `https://`; `socks5h` resolves names at the proxy;
- export the variables in the **same shell that starts aist** — a running process never re-reads its environment.

## Which variable does what

| Variable | Read by | Purpose |
|---|---|---|
| `https_proxy` / `HTTPS_PROXY` | aist, kubectl (Go), curl | Proxy for HTTPS requests; Go reads both, uppercase first |
| `http_proxy` / `HTTP_PROXY` | same | Proxy for HTTP requests |
| `NO_PROXY` / `no_proxy` | Go, curl | Direct-connection exception list; Go prefers uppercase, curl prefers lowercase — set both to the same value |
| `ALL_PROXY` / `all_proxy` | curl and others | **Go ignores it**; setting it alone does nothing for aist/kubectl |

A value without a scheme is treated as `http://`.

## Writing the exception list

`NO_PROXY` matches the **host in the request URL**, not the resolved IP:

- `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16` only match **IP literals**;
- when an intranet service is reached by **domain name** (e.g. `https://git.corp.example.com` that resolves to `10.x`), add the domain suffix (`git.corp.example.com` or `.corp.example.com`);
- `.svc` / `.cluster.local` cover Kubernetes Service names; if the API server in your kubeconfig is an IP or another domain, add that exact value;
- `*` bypasses the proxy for everything; there is no "only these domains" negation — use a rule-based proxy (Clash / mihomo / privoxy) when you need precise control.

> [!TIP]
> Go always bypasses the literal `localhost`; other tools may not, so keep it in `NO_PROXY`. CIDR entries work in Go out of the box; curl needs **7.86.0+**.

## Verify

```bash
env | grep -i _proxy

# Public: verbose output should mention "Uses proxy env variable https_proxy" or SOCKS
curl -sv https://aistrun.cc/ -o /dev/null 2>&1 | grep -Ei "proxy|socks"

# Intranet IP: should show a direct Trying / Connected, not a proxy
curl -svk https://<api-server-host>:6443/healthz -o /dev/null 2>&1 | grep -Ei "trying|connected|proxy"
```

## Troubleshooting

### `kubectl exec` fails with `unable to upgrade connection: Forbidden`

`kubectl get` / `list` are ordinary requests, while `exec`, `attach` and `port-forward` need a protocol upgrade (SPDY / WebSocket). If the API server goes through a proxy or gateway that does not support upgrades, the result is a 403. Find the real API server address and add it to `NO_PROXY`:

```bash
kubectl config view --minify -o jsonpath='{.clusters[0].cluster.server}{"\n"}'
kubectl auth can-i create pods --subresource=exec -n <namespace>
```

- `can-i` returns `yes` but exec still 403s: the proxy/gateway is blocking the upgrade — bypass the proxy;
- `can-i` returns `no`: it is an RBAC problem, unrelated to the proxy — ask a cluster administrator to grant `pods/exec` (`create`) to the identity in your kubeconfig.

### Only aist should use the proxy, not the commands it runs

aist and the commands it runs share the same proxy environment variables, and the commands come from the model, so they cannot be adjusted one by one. Pick the option that matches your need:

- If you only want intranet and cluster traffic to skip the proxy, add those hosts to `NO_PROXY` (see above) — this is the common case;
- If you want "only traffic to the aist server goes through the upstream proxy, everything else direct", use a domain-splitting local proxy (Clash / mihomo / privoxy): point `https_proxy` at it and forward only the aist server domain upstream; everything else is dialed direct.

### aist still cannot connect after the export

Make sure the variables were exported in the **same shell that starts aist**. Remote commands run with `target=...` are unaffected by the local proxy; configure the target host instead.

## Not to be confused with the server-side reverse proxy

This page covers the **client-side egress proxy** (`https_proxy` / `NO_PROXY`). The Caddy / Nginx HTTPS reverse proxy in front of a self-hosted server is a different topic — see [HTTPS Reverse Proxy & Access](/deployment/reverse-proxy).
