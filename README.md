# ThingsPanel Edimax 本地只读插件（P013）
适用 Edimax SP-2101W V1、V2、V3 本地状态接口。免费插件，仅读取实际继电器状态和实时功率，**不支持开关、充电调度、任何 write/setup 控制**。不支持云 API、任意 XML/POST、任意 URL 和重定向。
## 安装配置
1. 本地维护者确认设备地址、固件、端口（默认10000）、认证版本和当前管理账户。V1 使用 explicit basic，V2/V3 使用 explicit digest；不自动降级，不提供默认口令。设备协议是明文 HTTP，Basic 会暴露认证给该设备连接，Digest 也不是 TLS；仅限隔离可信 LAN，禁止公网。上游口令只填服务访问凭据，不放目录、发现标识、日志。
2. 使用 ThingsPanel 官方签名目录安装 1.0.1；管理员配置 EDIMAX_ALLOWED_CIDRS 精确地址 /32（IPv6 /128），无 /0。端口 9001 /health；SDK 托管运行身份、service registry、per-device MQTT token，不能使用模拟凭据投产。
3. 配置 host、port、auth_mode、user、password、timeout_seconds（10）、interval_seconds（10）；见 examples/voucher.json。固定 HTTP POST /smartplug.cgi XML get，确认设备响应后才能发现绑定。
4. 外部 discovery number 对 endpoint host:port 哈希生成，设备号与平台命名空间分离。API 不含序列号，不冒称硬件唯一 ID；地址/主机名变化需要重新发现、解绑旧设备再绑定。
## 遥测
power_w：实时 W，保留原始符号/零；relay_on：真实 ON/OFF 映射 bool；observed_at 为采样 UTC。缺失/非法 XML/错误认证拒绝整个样本，不用猜测的 0 替代。不提供能量，控制字段只读。
## 安全和限制
认证模式固定要求匹配真实挑战；digest 支持 MD5/SHA-256 及 qop auth 或旧无 qop；未支持 sess/auth-int。连接禁止代理和跳转；每次 DNS 全地址受 allowlist，拒绝链路本地、多播、未指定地址；限 64KiB XML，禁止 DOCTYPE，超时重试指数退避；独立设备认证、失联离线恢复、取消/解绑关闭对应 worker。实际型号与固件请参照厂商接口并核对现场字段；验收记录见 docs/acceptance.md。

## 正式安装要求

管理员必须在 EDIMAX_ALLOWED_CIDRS 填写精确获准设备或 API 地址的 CIDR，无默认值，不允许 /0 或平台管理网络。正式镜像以非 root UID:GID 65534:65534 运行，绑定按 10s 刷新。
