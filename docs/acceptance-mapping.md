# 验收用例迁移映射（kos-network）

本文件是旧验收套件迁为单测后的追溯依据：每个旧用例、每条本期 AC 落到本仓的
`测试文件::测试名`，或标明属于内核（kosd）承载、不在本仓单测范围。设计依据
`tsic/kos-design@96d119fe8e44c35b79f1d4a148cb7d5ffbaf0e2a` 的
`kos-network/01-scope.md`、`design/contracts.md`、`verification/criteria.md`。
内核证据以本仓 `go.mod` 固定的 `github.com/tsic404/kosd@v0.0.0-20261113012500-50e5cf2d7313`
为准，升级依赖时随依赖更新。

## 盘点结论

| 分类 | 结论 |
|---|---|
| 已实现（本仓单测覆盖） | 页面声明、七项取值、入口动作面、证书状态与到期告警、告警确认、解析探测、台账投影、Provider 能力、打包清单与工件 |
| 按设计应有但缺失 | 无。未发现本仓声明了却无实现的展示项或动作；迁移中未改产品代码 |
| 不在本期（内核承载） | 入口准入与唯一性判定、目标应用不可变校验、反查 API、端口分配执行、依赖组件删除门禁、安装/卸载流水线由 kosd 实现；本仓只读取其结果，证据在各内核仓自己的测试，不在此复制 |
| 需要真实制品与 API 服务器 | 本仓打包产物的安装/卸载/重装，以及入口动作的真实创建、路径更新后的下游同步与删除，无法用进程内假依赖证明；保留为独立集成入口（见下） |

旧套件位于迁移前提交 `b5f756a` 的 `tests/acceptance/`（12 个 TC 目录、`support/`
与 `install/`）。本 head **仍保留该旧目录**：`make acceptance` 运行它，`support/`
同时保留在 `tests/acceptance/support`（旧入口）与 `tests/integration/support`
（迁移后独立入口）两处，待映射经评审确认后再单独清理旧目录，不把清理混入本 head。
12 个 TC 目录的断言已按本文件映射到 `pkg/network/` 单测或 `tests/integration/`
独立入口；`make integration` 只跑迁移后的独立入口。

## 独立集成入口

- 制品生命周期：`tests/integration/install/install_test.go::TestInstallAppearsAndUninstallWithdrawsOnlyThisProduct`
  - 断言：安装字节来自 `network.Artifact()` 并经 `packaging.Verify`；安装后页面与动作出现；卸载后本产品页面与动作消失、另一产品页面保留、入口对象/证书/台账数据保留；重装同一制品后页面与数据恢复。
- 入口动作契约：`tests/integration/endpoint-actions/endpoint_actions_test.go::TestEndpointActions__submit_create_update_and_delete_through_the_control_plane`
  - 断言：页面只声明三条控制面写入；创建被接受并落库；路径重写后下游 Ingress 路径随提交变化；删除后资源读回 404；缺 `spec.host` 的提交被拒绝，错误码为 `InvalidField` 且消息点名 `spec.host`。
- 命令：`make integration`（先按 Makefile 的 `ENVTEST_K8S_VERSION` 下载 envtest 控制面，再执行 `go test ./tests/integration/... -count=1 -v`）。
- 与内核证据的分工：kosd 的 `tests/acceptance/KOSD-TC-155/tc155_test.go::TestTC155SystemApplicationAppearsAndDisappears` 验证内核按清单安装/卸载任意组件；本仓安装用例只证明本仓发布的制品字节走通同一路径。
- 以上入口不计入 `pkg/network/` 单测覆盖率，也不被 94.48% 的数字抵消。

## AC 与用例映射

| AC | 旧用例 | 本仓行为 | 新单测 |
|---|---|---|---|
| NET-AC-1 | NET-TC-1 | 七项声明、来源类型、只读原因、入口动作、逐 host 探测答案与观测时间 | `package_test.go::TestDeclaration__accepts_the_declared_page_sources_routes_and_binding`、`::TestDeclaration__keeps_the_narrow_window_item_order`；`endpoints_test.go::TestEndpoints__renders_every_form_with_its_address_and_target`、`::TestEndpoints__projection_serializes_the_contract_field_names`；`certificates_test.go::TestCertificates__distinguishes_served_unserved_and_unready`；`ports_test.go::TestLedgerProjection__lists_every_entry_with_its_keys_conflicts_and_shared_medium`；`dns_test.go::TestResolution__probes_each_distinct_host_once_in_sorted_order`；`providers_test.go::TestProviders__lists_only_network_capabilities_with_their_verification`；`readings_test.go::TestRead__every_declared_item_resolves_from_its_source` |
| NET-AC-37 | NET-TC-73 | 主机名键与路径键互斥（双向）、键释放后的重新读取 | `endpoints_test.go::TestEndpoints__a_host_and_a_path_on_one_host_are_exclusive`；`actions_test.go::TestEndpointManifest__carries_every_field_the_form_holds` |
| NET-AC-37 | NET-TC-74 | 目标应用消失后的页面标记 | `endpoints_test.go::TestEndpoints__an_endpoint_whose_application_is_gone_is_marked_missing_target`；`readings_test.go::TestObserve__a_paused_application_is_not_a_missing_target` |
| NET-AC-37 | NET-TC-75 | 绕过接口的重复键逐个列出 | `endpoints_test.go::TestEndpoints__two_endpoints_on_one_key_are_both_marked_with_their_peer`；`ports_test.go::TestLedgerProjection__lists_every_entry_with_its_keys_conflicts_and_shared_medium` |
| NET-AC-38 | NET-TC-76 | 路径入口的表单字段与渲染 | `actions_test.go::TestEndpointManifest__carries_every_field_the_form_holds`；`endpoints_test.go::TestEndpoints__renders_every_form_with_its_address_and_target` |
| NET-AC-39 | NET-TC-77 | TCP/UDP 两个键空间、同协议重复、删除后释放 | `endpoints_test.go::TestEndpoints__l4_tcp_and_udp_ports_share_a_number_without_conflicting`；`ports_test.go::TestLedgerProjection__lists_every_entry_with_its_keys_conflicts_and_shared_medium` |
| NET-AC-39 | NET-TC-78 | mDNS 共享介质标注、同名同端口冲突、同名异端口并存 | `endpoints_test.go::TestEndpoints__a_multicast_entry_conflicts_only_on_the_same_name_and_port`；`ports_test.go::TestLedgerProjection__lists_every_entry_with_its_keys_conflicts_and_shared_medium` |
| NET-AC-40 | NET-TC-79 | 入口 spec 的签发者引用与入口状态解析出的签发者 | `endpoints_test.go::TestEndpoints__renders_the_tls_and_auth_references_the_spec_declares`；`endpoints_test.go::TestEndpoints__an_endpoint_without_tls_carries_no_certificate_and_a_served_one_carries_readiness` |
| NET-AC-40 | NET-TC-80 | 证书状态一等项、14 天窗口告警、入口状态记录签发组件 | `certificates_test.go::TestCertificates__distinguishes_served_unserved_and_unready`；`certificates_test.go::TestCertificateAlerts__lists_only_certificates_that_need_attention`；`certificates_test.go::TestCertificateAlerts__warns_at_the_fourteen_day_boundary` |
| NET-AC-79 | NET-TC-169 | 三条动作声明、提交体字段、缺字段交给控制面判定 | 单测 `package_test.go::TestDeclaration__accepts_the_declared_page_sources_routes_and_binding`；`actions_test.go::TestEndpointManifest__carries_every_field_the_form_holds`、`::TestEndpointManifest__lets_the_control_plane_judge_absent_optional_fields`；独立契约 `tests/integration/endpoint-actions/endpoint_actions_test.go::TestEndpointActions__submit_create_update_and_delete_through_the_control_plane` |
| NET-AC-80 | NET-TC-170 | 确认只写本浏览器、刷新保持、另一浏览器不受影响、换证重现、服务端状态不变 | `acknowledge_test.go::TestAcknowledgements__an_acknowledged_alert_stays_acknowledged_until_the_certificate_changes` |
| NET-AC-81 | NET-TC-171 | 确认的浏览器归属、无答案探测仍是结果、观测时间与证书/告警/入口不变、窄窗顺序 | `acknowledge_test.go::TestAcknowledgements__an_acknowledged_alert_stays_acknowledged_until_the_certificate_changes`；`dns_test.go::TestResolution__an_empty_answer_is_a_result_not_a_failure`；`package_test.go::TestDeclaration__keeps_the_narrow_window_item_order` |
| KOSD-AC-72（本仓工件） | `tests/acceptance/install` | 清单字段、摘要覆盖、安装保留语义 | 单测 `package_test.go::TestPackageArtifactCarriesTheManifestAndItsDigest`（清单、摘要、无资产、摘要随清单变化）；集成 `tests/integration/install/install_test.go::TestInstallAppearsAndUninstallWithdrawsOnlyThisProduct`（安装/卸载/重装发布字节） |

## 旧用例逐项处置

内核证据以 `github.com/tsic404/kosd@v0.0.0-20261113012500-50e5cf2d7313` 的符号为准；
本仓只负责读投影、清单与真实入口动作的契约，不复制内核写入/调和实现。

| 旧用例 | 本仓证据 | 内核/独立证据 |
|---|---|---|
| NET-TC-1 | 逐项读取、逐 host 答案与观测时间：`readings_test.go::TestRead__every_declared_item_resolves_from_its_source`、`dns_test.go::TestResolution__probes_each_distinct_host_once_in_sorted_order` 等（见上表） | 页面外壳的渲染由 kosd `pkg/pages` 与 console 承载，不在本仓单测 |
| NET-TC-73 | 双向互斥与释放：`endpoints_test.go::TestEndpoints__a_host_and_a_path_on_one_host_are_exclusive` | 内核验收 `tests/acceptance/NET-TC-73/tc73_test.go::TestTC73KeyMutexAndRelease`；台账单元 `pkg/endpoint/ledger_test.go::TestLedgerMakesHostAndPathExclusive` |
| NET-TC-74 | 页面标记与暂停判定：`endpoints_test.go::TestEndpoints__an_endpoint_whose_application_is_gone_is_marked_missing_target`、`readings_test.go::TestObserve__a_paused_application_is_not_a_missing_target` | 内核验收 `tests/acceptance/NET-TC-74/tc74_test.go::TestTC74TargetAppIsImmutableAndReverseLookupMatchesDeletion`、`::TestTC74CascadeSettlesTheSurvivor` |
| NET-TC-75 | 重复键双方带对端：`endpoints_test.go::TestEndpoints__two_endpoints_on_one_key_are_both_marked_with_their_peer`；台账具体对端：`ports_test.go::TestLedgerProjection__lists_every_entry_with_its_keys_conflicts_and_shared_medium` | 内核验收 `tests/acceptance/NET-TC-75/tc75_test.go::TestTC75DuplicatesCreatedAroundTheAPIAreConflicts`、`::TestTC75ConflictsReachTheEarlierHolder` |
| NET-TC-76 | 表单字段与渲染：`actions_test.go::TestEndpointManifest__carries_every_field_the_form_holds`、`endpoints_test.go::TestEndpoints__renders_every_form_with_its_address_and_target` | 内核验收 `tests/acceptance/NET-TC-76/tc76_test.go::TestTC76PathEndpointNeedsCapabilityAndDeclaration`、`::TestTC76RouteBlockedIsAVisibleFailure`；路由单元 `pkg/endpoint/route_test.go::TestIngressRouteCarriesTheHostPathAndBackend` |
| NET-TC-77 | 两个 L4 键空间、同协议重复与释放：`endpoints_test.go::TestEndpoints__l4_tcp_and_udp_ports_share_a_number_without_conflicting`；台账键与对端：`ports_test.go::TestLedgerProjection__lists_every_entry_with_its_keys_conflicts_and_shared_medium` | 内核验收 `tests/acceptance/NET-TC-77/tc77_test.go::TestTC77L4PortAllocation`；键空间单元 `pkg/endpoint/spec_test.go::TestKeysOfSeparatesTheKeySpaces` |
| NET-TC-78 | mDNS 共享介质、同名同端口冲突、同名异端口并存：`endpoints_test.go::TestEndpoints__a_multicast_entry_conflicts_only_on_the_same_name_and_port`；台账：`ports_test.go::TestLedgerProjection__lists_every_entry_with_its_keys_conflicts_and_shared_medium` | 内核验收 `tests/acceptance/NET-TC-78/tc78_test.go::TestTC78MulticastShape`；共享介质投影 `pkg/endpoint/ledger_test.go::TestProjectionListsUnmanagedAndSharedMedium` |
| NET-TC-79 | 签发者引用与状态：`endpoints_test.go::TestEndpoints__renders_the_tls_and_auth_references_the_spec_declares`、`::TestEndpoints__an_endpoint_without_tls_carries_no_certificate_and_a_served_one_carries_readiness` | 内核验收 `tests/acceptance/NET-TC-79/tc79_test.go::TestTC79DependentComponentDeletionIsBlocked`；签发者解析 `pkg/endpoint/certificate_test.go::TestComponentRefsBindsTheSpecReferenceAndTheStatusResolution` |
| NET-TC-80 | 证书项与 14 天边界：`certificates_test.go::TestCertificates__distinguishes_served_unserved_and_unready`、`::TestCertificateAlerts__warns_at_the_fourteen_day_boundary` | 内核验收 `tests/acceptance/NET-TC-80/tc80_test.go::TestTC80CertificateStateAndExpiryAlert`；窗口判定 `pkg/endpoint/certificate_test.go::TestCertificateAlertCoversExactlyTheWarningWindow` |
| NET-TC-169 | 单测：三条动作与精确路由 `package_test.go::TestDeclaration__accepts_the_declared_page_sources_routes_and_binding`；提交体逐字段 `actions_test.go::TestEndpointManifest__carries_every_field_the_form_holds`、`::TestEndpointManifest__lets_the_control_plane_judge_absent_optional_fields` | 独立契约：`tests/integration/endpoint-actions/endpoint_actions_test.go::TestEndpointActions__submit_create_update_and_delete_through_the_control_plane`（创建、路径更新后 Ingress 同步、删除 404、缺 `spec.host` 拒绝原因）；`make integration` |
| NET-TC-170 | 真实告警投影上的读—确认—重读—换证：`acknowledge_test.go::TestAcknowledgements__an_acknowledged_alert_stays_acknowledged_until_the_certificate_changes` | 真实浏览器渲染由页面外壳（KOSD-C-53）承载，不在本仓单测 |
| NET-TC-171 | 确认、无答案探测的准确 host/观测时间/证书与告警不变：`dns_test.go::TestResolution__an_empty_answer_is_a_result_not_a_failure`、`acknowledge_test.go::TestAcknowledgements__an_acknowledged_alert_stays_acknowledged_until_the_certificate_changes`；窄窗声明顺序：`package_test.go::TestDeclaration__keeps_the_narrow_window_item_order` | 真实窄窗宿主渲染由页面外壳承载，不在本仓单测 |
| `install`（本仓工件） | 清单与摘要：`package_test.go::TestPackageArtifactCarriesTheManifestAndItsDigest` | 安装/卸载/重装发布字节：`tests/integration/install/install_test.go::TestInstallAppearsAndUninstallWithdrawsOnlyThisProduct`（`make integration`）；内核组件安装语义：`tests/acceptance/KOSD-TC-155/tc155_test.go::TestTC155SystemApplicationAppearsAndDisappears` |

## 清理顺序（如实记录，不补造签核）

本 head 暂时保留旧 `tests/acceptance/` 及其 `support/`、`install/` 入口，并恢复
`make acceptance` 目标，以便在映射获确认前旧门禁仍然可运行。

此前的提交在同一提交内先迁移并删除旧目录；映射签核发生在删除之后的评审轮次，
仓库中没有清理前已获签核的可访问记录。`b5f756a` + 本 head 单测、保留旧目录时的
通过是**事后重放**，不当作清理前签核，也不把本轮评审倒填为清理前确认。

清理旧目录的动作留到映射获确认之后另行执行；本 head 只恢复旧入口、不改写上述
顺序偏差。尚未有进程内等价证据的独立验收（制品安装、真实入口动作）保留在
`tests/integration/`，不受后续清理影响。

## 覆盖率口径

- 命令：`make cover`；Go 语句覆盖率（非差异覆盖、非行命中近似）。
- 分母：`pkg/network/` 全部生产源码的可执行语句，零命中文件计入。
- 排除：测试文件、`go.mod` 依赖的第三方代码；本仓无生成代码。
- 基线（迁移前 `b5f756a`，仅 `package_test.go`）：同一条 `go test ./pkg/... -covermode=count -coverprofile` 实测 `21/290`。
- 迁移后：同提交 `make cover` 实测 `274/290 = 94.48%`；`make cover-negative` 校验覆盖率门禁本身拒绝低于阈值的实测值。
- `tests/integration/` 不计入上述分母，也不计入覆盖率分子。

## 清理范围（待映射确认后执行）

映射获确认后，另行删除 `tests/acceptance/` 的 12 个 TC 目录、`support/` 与
`install/`，并删除 `make acceptance` 目标。迁移后的独立入口
（`tests/integration/install`、`tests/integration/endpoint-actions`）保留，`make
integration` 与 CI 集成作业只跑它们。

当前 head 的 Makefile 同时保留 `acceptance`（旧套件，`make acceptance` 可运行，
本轮不在 CI 重复执行）与 `integration`（独立入口）两个目标；CI 单元作业跑
`lint`/`test`/`cover`/`cover-negative`，集成作业跑 `make integration`（目标内已带 `-v`）。
旧套件在本 head 以 `make acceptance`（内部为 `go test ./tests/acceptance/...
-count=1 -v -p 1`）实测 13 个包全部通过：NET-TC-1、NET-TC-73…80、NET-TC-169…171
与 `install`，`support/` 无测试文件。各包自起 envtest 控制面，并发启动会超时，
因此该目标串行执行；完整输出附在同一完整 head 的交付说明中。
