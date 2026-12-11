# kos-network 参考

本页承载从根 README 移出的模块布局、页面声明、证书告警确认与打包细节。读者入口与最短示例留在 [根 README](../README.md)；验收用例映射见 [acceptance-mapping.md](acceptance-mapping.md)。

## 模块布局

| 目录 | 模块 | 契约 |
|---|---|---|
| `pkg/network/declaration.go` | 页面声明：展示项、来源类型、只读原因、入口动作 | `NET-C-1`、`NET-C-2`，引用 `DASH-C-22`、`KOSD-C-53` |
| `pkg/network/endpoints.go` | 入口逐项读取：五形态、目标应用、准入冲突 | `NET-C-1`，引用 `KOSD-C-43`～`KOSD-C-45` |
| `pkg/network/certificates.go` | 证书状态、到期告警与证书身份 | `NET-C-1`、`NET-C-3`，引用 `KOSD-C-46` |
| `pkg/network/acknowledge.go` | 发起浏览器本地的告警确认 | `NET-C-3`，引用 `KOSD-C-53` |
| `pkg/network/ports.go` | 端口台账投影与冲突 | `NET-C-1`，引用 `KOSD-C-44` |
| `pkg/network/dns.go` | 读时域名解析探测 | `NET-C-1`，引用 `KOSD-C-53` |
| `pkg/network/providers.go` | 网络 Provider 能力 | `NET-C-1`，引用 `KOSD-C-47` |
| `pkg/network/actions.go` | 入口创建、修改、删除，只经控制面 API | `NET-C-2`，引用 `KOSD-C-12` |
| `pkg/network/manifest.go` | 打包清单与带摘要的工件 | `KOSD-C-17`、`KOSD-C-18`，引用 `SDK-C-3`、`SDK-C-4` |
| `pkg/network/*_test.go` | 生产包单测：页面读模型、入口动作、证书告警、台账、探测与 Provider | `NET-AC-1`、`NET-AC-37`～`AC-40`、`NET-AC-79`～`AC-81`、`KOSD-AC-72`（本仓工件） |
| `docs/acceptance-mapping.md` | 旧验收用例到单测的逐项映射与清理记录 | `03-acceptance.md` 的对应条目 |

## 页面声明

网络页是九页中的面板页，不是 `App`，也不创建 iframe（`DASH-C-22`；ADR-033：默认 UI-only、无自有后端）。
每个展示项声明来源类型与来源，按 `KOSD-C-53` 判定：

| 项 | 来源 | 只读 | 说明 |
|---|---|---|---|
| `endpoints` | 对象源：入口 | 否 | 五形态与目标应用；每行带 `resourceVersion`，修改/删除的前置条件取自这里；修改入口为 `update-endpoint` |
| `certificates` | 对象源：入口 | 是 | 证书状态，签发者取入口状态 |
| `certificate-alerts` | 计算源：证书有效期 | 是 | 到期前 14 天的告警；确认是浏览器本地写入，不是控制面写入 |
| `port-ledger` | 对象源：台账投影 | 是 | 键、冲突对象与共享介质说明 |
| `domain-resolution` | 探测源 | 是 | 读时探测结果，观测时间随读取给出 |
| `providers` | 对象源：Provider | 是 | `network.*` 能力、校验结果与条件 |
| `certificate-alert-acknowledgements` | 本地源 | 是 | 浏览器存储 `kos-network.certificate-alert-acknowledgements` |

只读项都给出原因且不提供修改入口。入口动作只有三条，都是控制面 API 的写请求：

| 动作 | 方法 | 路径 |
|---|---|---|
| `create-endpoint` | POST | `/api/v1/resources/Endpoint?namespace={namespace}` |
| `update-endpoint` | PUT | `/api/v1/resources/Endpoint/{name}?namespace={namespace}` |
| `delete-endpoint` | DELETE | `/api/v1/resources/Endpoint/{name}?namespace={namespace}` |

本仓不直接写 Ingress、Service 或证书：路由对象由入口调和器独占写（`KOSD-C-43`），页面拿不到集群凭据。

## 证书告警确认（数据约定）

确认状态属浏览器本地源：本仓定义记录的形状与判定规则，页面写发起浏览器的存储，不进集群对象投影、
不进偏好库（`NET-C-3`、`KOSD-C-53`）。提醒的身份是入口与证书的「签发者 + 到期时刻」；证书更换或续签
改变这个身份，所以确认过的提醒对新证书重新出现。确认从不修改入口对象或其条件。

本仓声明的存储与过滤约定：

- 存储键 `kos-network.certificate-alert-acknowledgements`，值是 JSON 对象，键为告警的 `identity`，值为确认时刻（RFC 3339）。
- `certificate-alerts` 的每个告警带 `identity`；读取规则只返回 `identity` 未出现在本浏览器记录里的告警，另一浏览器没有该记录，提醒照常显示。
- 确认只增写本浏览器存储，不发任何控制面请求；入口对象与条件不因确认而变化。
- 本地项在页面投影里只有存储键，不带 `value` 或 `observedAt`；其他六个服务端条目才带值、来源与观测时间。

**当前桌面限制**：以上是数据与读取规则，不是当前桌面的已实现行为。当前桌面版本（kos-dashboard）把这些网络条目交给通用值/表格渲染，不读取该存储键、不按 `identity` 过滤，也不绘制确认控件，因此「确认后本浏览器不再显示」尚未在指定桌面版本成立。核对页面时不要把确认当作可见行为；该交互需要桌面侧实现，不在本仓范围内。

## 打包

`kos-sdk` 的打包工具产出工件：`manifest.json`、`digest` 与作者声明的资产，摘要覆盖清单与全部资产
（`SDK-C-3`、`SDK-C-4`）。网络页是服务端投影，由控制台外壳渲染，因此包内没有 UI 资产，摘要只覆盖清单。
第一方与第三方使用同一路径，工具不读产品身份。`pkg/network.Artifact()` 是在本仓生成该工件唯一入口。

清单字段固定为内核 `KOSD-C-18` 的集合：`identifier`、`version`、`frameworkVersion`、`contributions`、
`dependencies`、`permissions`、`configuration`、`retention`。本产品的 `permissions` 声明网络页读取的
`Endpoint`、`Application`、`Provider` 三类；`retention` 声明 `pages` 随卸载删除（数据由内核对象承载，不受影响）。
安装请求以组件 `spec.package.reference` 与 `spec.package.digest` 指向该工件字节，内核校验摘要与清单后装载。

## 边界

- 不实现 SMB/NFS/iSCSI/WebDAV/FTP 协议栈、DNS 服务器或 CNI（`KOSD-NG-11`）。
- 不直接写 Ingress、Service 或证书，不提供绕过 kosd 的入口写路径。
- 只引用其他项目的契约条目，不复制判据。
