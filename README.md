# kos-network

KOS 系统应用：网络视图扩展包。面向在 KOS 桌面查看入口、证书、端口台账、解析探测与 Provider 能力的集群使用者。

- 交付形态：只贡献一个面板页 `network`；页面是服务端数据投影，由控制台外壳渲染，包内没有 UI 资产，摘要只覆盖清单。
- 页面：七项展示；入口创建、修改与删除是三条控制面写；证书到期提醒的确认只是本仓声明的浏览器本地存储约定，当前桌面版本未提供该确认控件（见当前限制）。
- 设计条款：内部设计仓 `tsic/kos-design` 的 `kos-network/`（需访问权限；不是公开上手前提）。

## 边界

- 不实现 SMB/NFS/iSCSI/WebDAV/FTP 协议栈、DNS 服务器或 CNI（KOSD-NG-11）。
- 不直接写 Ingress、Service 或证书，不提供绕过 kosd 的入口写路径；页面拿不到集群凭据。
- 只读项给出原因且不提供修改入口；只引用其他项目的契约条目，不复制判据。

## 当前交付与限制

- 七项展示：入口、证书、到期提醒、端口台账、域名解析、Provider 能力与浏览器本地确认记录；每项带来源类型，只读项带只读原因。确认记录目前只是本仓声明的数据约定，当前桌面未绘制确认控件。
- 入口动作只有三条控制面写（创建、修改、删除 `Endpoint`）；路由对象由入口调和器独占写（KOSD-C-43）。
- **打包命令**：`make pack` 调用 `pkg/network.Artifact()`，经 kos-sdk 的打包路径写出 `dist/kos-network.tar` 与 `.digest`；集成测试也直接调用同一函数。

## 前置

- 构建与自测：Go（模块语言版本见 `go.mod`）、`make`。
- 装载与查看页面：可用的 KOS 集群（kosd 控制面与桌面）、可登录账号；要有入口与证书对象，解析探测需要 DNS 可达。
- 装载需要先有可装载的制品字节；`make pack` 生成，见上节。

## 制品（本机实测）

`pkg/network.Artifact()` 是公共 Go API，返回经 kos-sdk 打包的包、档案字节与错误；`make pack` 调用它写出 `dist/kos-network.tar` 与 `.digest`。2026-12-11 在本机调用该函数实测：摘要 `sha256:35a98f6160209eef8f69deaf07c4a80f585f914820ca2f1ccadfe39750c0525c`，包大小 1244 字节。合入 `main` 或推送 `v*` 标签后，CI 的 `publish` 作业把同一包与 `.digest` 发布到 `ghcr.io/tsic404/kos-network`（标签 `main`、`sha-<提交短码>` 或标签名），可用 `oras pull ghcr.io/tsic404/kos-network:<tag>` 取回；`make integration` 仍把该制品装进 envtest 控制面。

## 入口与观察终点

E5 共通的包投递、组件创建、激活确认与清理只由 kosd 维护，唯一公开操作入口是 [kosd「扩展装载」](https://github.com/tsic404/kosd/blob/main/README.md#扩展装载)。本页不复制这些步骤：按该指南核对适用的 kosd、桌面与本应用制品版本、依赖和包摘要，只在已授权、隔离且可复位的测试集群操作；没有同版安全步骤、授权或环境前置时停止装载与删除，并记录缺项与未执行步骤。

本应用制品与前置：

- 制品：`make pack` 输出 `dist/kos-network.tar` 与 `.digest`（来自 `pkg/network.Artifact()`）；2026-12-11 本机调用摘要 `sha256:35a98f6160209eef8f69deaf07c4a80f585f914820ca2f1ccadfe39750c0525c`（1244 字节），合入后按上节发布到 `ghcr.io/tsic404/kos-network`。
- 依赖与适用版本：kosd 页面服务、桌面、DNS 可达；框架版本 `1.1`。
- 角色与样本：Owner/Member/Guest；合成入口与证书对象。
- 桌面入口：网络面板。

装载后按以下路径观察：

1. 从桌面打开网络页；六个服务端条目（入口、证书、到期提醒、端口台账、域名解析、Provider 能力）带来源类型与观测时间，页面不报错。
2. 第七项是浏览器本地源：投影只下发存储键，不带 `value` 或 `observedAt`，当前桌面也不补读本地存储，因此它不显示确认记录或观测时间。
3. 只读项（证书、到期提醒、台账、解析、Provider）显示原因且没有修改入口；Guest 看不到入口动作，直接写请求被控制面拒绝。
4. 域名不可解析时探测结果标为失败并更新观测时间；Provider 能力不可用时给出原因，不呈现编造值。证书条目显示状态与到期告警；当前桌面不读确认存储键、不按 `identity` 过滤，也没有确认控件，不把「确认后不再显示」当作当前版本的验收预期。

贡献退场（停用或卸载后页面与入口撤下）由 kosd 指南的恢复与清理负责，本页只陈述预期可观察结果，不复述步骤。

**已验证**：2026-12-11 该制品通过当前控制面的包校验（`extension.Read` 与 `Package.Verify`，标识与摘要一致）；未在集群装载。

**未验证**：真实集群的装载与网络页观察未执行。缺前置：已授权的隔离测试集群（kosd 控制面与桌面）、控制面读取包目录与创建 `SystemComponent` 的权限、可登录账号、合成入口与证书对象、DNS 可达，以及一个已有且经核验证的制品文件。本环境只有 `kubectl` 而无集群上下文；不以 `make test`、夹具或静态阅读代替该终点。
## 只读安全路径

只读身份只能浏览七项与只读原因，页面没有写入口；入口动作由控制面按角色与所有权再判一次。核对只读行为不需要创建或删除任何入口。

## 构建与测试

```sh
make lint           # gofmt 检查 + go vet
make verify         # lint 的兼容入口，默认 make 与 all 目标执行它
make test           # 生产包单测（进程内：假集群与固定解析器）
make cover          # 单测语句覆盖率门禁（默认 ≥80%）
make cover-negative # 证明门禁会拒绝低于阈值的覆盖率
make integration    # 迁移后的独立入口：制品生命周期与入口动作契约（envtest）
```

旧验收套件到单测的逐项对照见 [`docs/acceptance-mapping.md`](docs/acceptance-mapping.md)。

## 文档

- [参考：模块布局、页面声明与确认规则](docs/reference.md)
- [验收用例迁移映射](docs/acceptance-mapping.md)

## 当前桌面限制

证书到期提醒的确认只在本仓的声明与读取规则中定义：存储键 `kos-network.certificate-alert-acknowledgements`、告警 `identity` 与过滤规则见[参考](docs/reference.md#证书告警确认数据约定)。当前桌面版本（kos-dashboard）把这些网络条目交给通用值/表格渲染，不读取该存储键、不按 `identity` 过滤，也不绘制确认控件，因此「确认后本浏览器不再显示」尚未在指定桌面版本中实现。核对只读页面时不要求该交互，也不以测试读取规则代替桌面行为。

## 兼容旧链接

以下章节的内容已迁入本仓文档；原锚点保留在此，存量链接可继续定位到新章节。

- <a id="模块布局"></a>[模块布局](docs/reference.md#模块布局)
- <a id="页面声明"></a>[页面声明](docs/reference.md#页面声明)
- <a id="证书告警确认"></a>[证书告警确认](docs/reference.md#证书告警确认数据约定)
- <a id="打包"></a>[打包](docs/reference.md#打包)
