# Dr. Edward J. Chen, MD · Go 服务

供单诊所使用虚构数据验证工作流的原型。配套 [Vue 前端](https://github.com/lvzhe/hospital-web)。请勿录入真实病历或用于实际开方。

## 本机运行

安装 Go 1.25 和 C 编译器（SQLite 使用 CGO）。在仓库根目录执行以下命令。

```sh
go test ./...
go build .
DEMO=1 ./hospital-service
```

macOS 如果默认编译器不兼容，先执行 `export CC=/usr/bin/clang`。服务默认监听 127.0.0.1 的 8080 端口。前端另开终端启动。演示数据库只驻留内存，重启后重置。验证码固定为 123456。请勿将演示环境暴露到公网。

## 配置与接口

| 环境变量 | 说明 |
| --- | --- |
| PORT | 本机 HTTP 端口，默认 8080 |
| DEMO | 设为 1 启用虚构账号和内存数据，忽略下列数据库设置 |
| DATABASE_URL | PostgreSQL 连接串。留空使用 SQLite |
| SQLITE_PATH | 默认 clinic.db，请使用受限目录 |
| STAFF_JSON | 联系方式到角色的 JSON 映射，如 `{"doctor@example.invalid":"doctor"}`。可用角色有 doctor、nurse、admin。使用小写邮箱，未配置者为患者 |
| OTP_WEBHOOK、OTP_TOKEN | 非演示模式需要自备 HTTPS 短信或邮件网关。服务携带 Bearer 令牌 POST 包含 contact 和 code 的 JSON，要求返回 2xx |
| MWL_DIR、STATION_AET | 可选的隔离测试目录与超声工作站 AE Title，后者默认 DC3 |

非演示模式需在 HTTPS 同源反向代理后使用，凭 Secure、HttpOnly 会话 Cookie 访问。验证码有效期 5 分钟，最多尝试 5 次。内存会话 8 小时有效，重启失效。

GET /api/info 查询演示标记。其余接口使用 POST、JSON 和 `X-Clinic: 1` 请求头。

- /api/code 与 /api/login 分别接收 Contact、Contact 和 Code。
- /api/state 按角色返回患者自己的问卷、医护工作队列或管理端问卷和最近 100 条审计事件。
- /api/action 接收 visits.go 的 Action。修改就诊时传 Op、ID、Revision。冲突后重新读取状态再提交。问卷优先匹配初诊或复诊，回退到通用问卷。已开始的就诊保留问卷快照。
- /api/logout 使当前会话失效。

## 集成边界

超声申请可手动导出为 DICOM 数据集 .wl，供支持文件目录的 Orthanc Modality Worklists 插件读取。仅连接隔离的测试目录。ready 仅表示写入成功，需另行验证设备查询、字符集、撤单清理和结果关联。未配置目录时不能下发。实验室结果、运单号均为手工录入。处方是内部记录。

当前 clinic_state 表以单行 JSON 保存诊所状态和写入审计，通过版本号控制冲突。适合小规模联调。正式使用前需拆分存储、处理附件和备份、补齐访问审计和权限范围、强化身份验证与限流，并完成隐私、安全及临床验收。

## 患者资料与问诊

患者的 /api/state 返回自己的 Registration（含 Profile、Complete、Revision）。调用 /api/action 时使用 draftProfile 暂存首次资料，使用 saveProfile 完成注册或修改资料，两者均需传入当前 Revision 和 Profile。资料归属由登录会话确定。修改联系电话不会改变登录凭证。

建档后才允许 start。问卷 save 和 submit 提交 ID、Revision、Language、Answers 及可选的 ReportedLb，服务端从患者资料生成快照。旧版本的结构化资料可从最近一次就诊沿用。历史问诊不随资料更新而改变。
