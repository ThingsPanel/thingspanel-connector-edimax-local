# P013 验收记录
- 查重：GitHub ThingsPanel 256 仓名称/说明 Edimax 0；开放 PR Edimax 0；本机无同名；公开市场可见 20 条无 Edimax（不承诺申请中/私有记录）；P001 HTTP GET 不是 Edimax 固定 XML POST 协议。
- 固定来源 EVCC 458a0261dd771587cf944ce4dc2971eade9f9942： templates/definition/meter/edimax.yaml、templates/definition/charger/edimax.yaml、meter/edimax/connection.go、meter/edimax/auth.go、meter/edimax/connection_test.go；参考 MIT 许可随附。SP-2101W API 端口10000，/smartplug.cgi，固定 CMD get，Device.System.Power.State，NOW_POWER/Device.System.Power.NowPower；Basic V1、Digest V2/V3。charger 任务仅复用只读计量能力，未实现任何开关。
- XML 真实格式、缺字段/非法数值/DOCTYPE/控制响应/额外根元素拒绝。HTTP 模拟真实固定 read、Basic/Digest challenge-response（实算 MD5 response）、禁止模式降级、拒绝未经 allowlist 和重定向。不访问真实设备。
- SDK HTTP health/form/discovery/control rejection；无口令泄露；原始外部设备号与平台命名空间分离。模拟管理 API 真实认证、设备 token 轮换、故障恢复、解绑。实际本机独立 Mosquitto telemetry/online（非真正租户 ACL）。
- 代码、离线模拟与 wire 通过才可标记模拟完成。平台验收/真机验收未完成，镜像未正式发布、市场未提交。
