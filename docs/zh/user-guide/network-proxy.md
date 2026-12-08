# 网络代理与内网直连（HTTP / SOCKS5）

AIST 客户端的 HTTP 请求（登录、`POST /v1/proxy/chat/completions`）与它执行的本地命令都会遵循标准代理环境变量。常见场景是：只有代理能访问 `aistrun.cc` 或公网，而 Kubernetes API Server、内网主机必须直连。

> [!NOTE]
> 示例假设的“你”是办公网里的一名运维或研发：本机通过 SSH 跳板机或代理出网，手里有目标集群的 kubeconfig。**这不要求你是集群管理员**：`kubectl` 能做什么由 kubeconfig 绑定的 RBAC 决定，可能只有 `get` / `list`；`exec`、`port-forward` 等需要集群管理员单独授权。代理配置只改变流量出口，不改变你在集群里的权限。

## 核心原则

- 代理变量只影响**启动 aist 的那个 shell** 及其子进程。`target=...` 的远端 SSH 命令不会继承本机代理（SSH 默认不转发环境变量），需要在目标机单独配置。
- `https_proxy` / `http_proxy` 决定请求的出口；`NO_PROXY` 是例外名单，用来把内网和集群 API Server 排除掉。
- aist、kubectl、curl 读同一组变量，但大小写偏好不同，所以大小写两个都设，且值保持一致。

## 示例：出网走代理，内网直连

假设本机 `127.0.0.1:1080` 已经有一个可用的 SOCKS5 代理（代理服务如何启动由你决定，例如 `ssh -D` 动态隧道或本地规则代理）：

```bash
export https_proxy=socks5://127.0.0.1:1080
export http_proxy=socks5://127.0.0.1:1080
export NO_PROXY="localhost,127.0.0.1,::1,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,169.254.0.0/16,100.64.0.0/10,.svc,.cluster.local,.local"
export no_proxy="$NO_PROXY"

# 在同一个 shell 里启动 aist：aist 与它执行的本地命令都会继承这份环境
aist
```

- 只把**出网**流量交给代理，私网网段与集群域名直接连；
- 代理值支持 `socks5://`、`socks5h://`、`http://`、`https://`，`socks5h` 表示由代理解析域名；
- 变量要在**启动 aist 的同一个 shell** 里 export，已运行的进程不会重新读取环境变量。

## 变量怎么选

| 变量 | 读取方 | 说明 |
|---|---|---|
| `https_proxy` / `HTTPS_PROXY` | aist、kubectl（Go）、curl | HTTPS 请求的代理；Go 两个都读、大写优先 |
| `http_proxy` / `HTTP_PROXY` | 同上 | HTTP 请求的代理 |
| `NO_PROXY` / `no_proxy` | Go、curl | 直连例外名单；Go 大写优先、curl 小写优先，两个设成同一个值 |
| `ALL_PROXY` / `all_proxy` | curl 等 | **Go 不读**，只设它对 aist / kubectl 无效 |

不写协议头时按 `http://` 处理。

## 例外名单怎么写

`NO_PROXY` 匹配的是**请求 URL 里的 host**，不是解析后的 IP：

- `10.0.0.0/8`、`172.16.0.0/12`、`192.168.0.0/16` 只对**直接写 IP** 的地址生效；
- 通过**内网域名**访问（如 `https://git.corp.example.com`，即使解析到 `10.x`）时，要加域名后缀（`git.corp.example.com` 或 `.corp.example.com`）；
- `.svc` / `.cluster.local` 覆盖集群内 Service 域名；`kubeconfig` 里的 API Server 若是 IP 或别的域名，按实际值补；
- `*` 表示全部直连；没有“只让某个域名走代理”的取反写法，需要精确控制时请用规则代理（Clash / mihomo / privoxy 等）。

> [!TIP]
> Go 对字面量 `localhost` 会自动绕过代理，其他工具不一定，所以仍建议显式写进 `NO_PROXY`。CIDR 写法在 Go 中一直支持，curl 需要 **7.86.0+**。

## 验证

```bash
env | grep -i _proxy

# 外网：verbose 输出里应出现 "Uses proxy env variable https_proxy" 或 SOCKS 字样
curl -sv https://aistrun.cc/ -o /dev/null 2>&1 | grep -Ei "proxy|socks"

# 内网 IP：应看到直接 Trying / Connected，而不是代理
curl -svk https://<api-server-host>:6443/healthz -o /dev/null 2>&1 | grep -Ei "trying|connected|proxy"
```

## 常见问题

### `kubectl exec` 报 `unable to upgrade connection: Forbidden`

`kubectl get` / `list` 是普通请求，而 `exec`、`attach`、`port-forward` 需要协议升级（SPDY / WebSocket）。如果 API Server 被代理了，而代理或网关不支持升级，就会返回 403。先查 API Server 的真实地址，再把它加进 `NO_PROXY`：

```bash
kubectl config view --minify -o jsonpath='{.clusters[0].cluster.server}{"\n"}'
kubectl auth can-i create pods --subresource=exec -n <namespace>
```

- `can-i` 为 `yes` 却仍 403：代理/网关没有放行升级，绕过代理即可；
- `can-i` 为 `no`：是 RBAC 权限问题，与代理无关；需要集群管理员为你的 kubeconfig 身份授予 `pods/exec`（`create`）权限。

### 只想让 aist 自己走代理，执行的命令不走

aist 与它执行的命令共用同一份代理环境变量，命令又由模型生成，无法逐条调整。按需求选一种做法：

- 只是不想让内网、集群流量过代理：把它们加进 `NO_PROXY`（见上文），这是最常见的情况；
- 想要“只有访问 aist 服务端的流量走代理、其他一律直连”：用按域名分流的本地代理（Clash / mihomo / privoxy 等），`https_proxy` 指向它，规则里只把 aist 服务端域名转发到上游，其余请求由它直连。

### aist 起来后仍然连不上

确认变量是在**启动 aist 的同一个 shell** 里 export 的。远端 `target=...` 的命令不受本机代理影响，需要在目标机配置。

## 与服务端反向代理的区别

本文讲的是**客户端出网代理**（`https_proxy` / `NO_PROXY`）。服务端部署时前置的 Caddy / Nginx HTTPS 反向代理是另一件事，见 [HTTPS 反向代理与后台防护](/zh/deployment/reverse-proxy)。
