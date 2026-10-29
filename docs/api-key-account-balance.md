# API Key 查询账户余额

兼容 new-api 的 API Key 账户余额查询协议。无需新增用户访问令牌；外部工具使用原有 API Key 即可查询，前提是该 Key 的所有者允许公开账户余额。

## 用户设置

在「API 密钥 → 创建 / 编辑 → 高级设置」中设置「允许查询账户余额」。品牌界面和经典界面均提供该开关。

- 新建 Key 默认开启，可以手动关闭；注册时生成的初始 Key 同样开启。
- 升级前已存在的 Key 保持关闭，需要所有者手动开启。
- 旧客户端编辑 Key 时不传该字段，保留原设置；仅启停 Key 不改变该权限。
- 开启后，持有这把 Key 的人可读取所属账户的剩余余额和累计消耗。关闭后只返回原有的 Key 用量字段。

## 查询接口

```http
GET /api/usage/token/
Authorization: Bearer sk-YOUR_API_KEY
```

示例：

```sh
curl https://api.yuaiapi.com/api/usage/token/ \
  -H 'Authorization: Bearer sk-YOUR_API_KEY'
```

原有响应结构保持兼容。开启账户余额查询后，`data` 中增加可选的 `user_quota`：

```json
{
  "code": true,
  "message": "ok",
  "data": {
    "object": "token_usage",
    "name": "monitor",
    "total_granted": 6500000,
    "total_used": 1500000,
    "total_available": 5000000,
    "unlimited_quota": false,
    "model_limits": {},
    "model_limits_enabled": false,
    "expires_at": 0,
    "user_quota": {
      "total_available": 25000000,
      "total_used": 1000000
    }
  }
}
```

| 字段 | 含义 |
| --- | --- |
| `data.total_available` | 当前 Key 的可用额度，与旧版一致 |
| `data.total_used` | 当前 Key 的累计用量，与旧版一致 |
| `data.user_quota.total_available` | 所属账户钱包的实际可用余额 |
| `data.user_quota.total_used` | 所属账户已记账的累计消耗 |

金额以站点内部额度单位返回，除以 `GET /api/status` 的 `data.quota_per_unit` 后得到站点基础余额单位，展示币种按站点配置处理。例如 `quota_per_unit = 500000` 时，`25000000` 对应 `50` 个基础余额单位。钱包余额不包含订阅套餐的剩余权益。累计消耗可能等待批量记账完成后更新。

下游 new-api 或监控工具需要支持读取 `user_quota`；只读取旧的顶层额度字段，仍然会显示 Key 额度。若 `user_quota` 不存在，先检查该 Key 的查询开关。

## 权限和缓存

查询遵守 Key 的 IP 白名单。已过期或已耗尽的 Key 仍可查询，已禁用的 Key 或已封禁的账户不能查询。

账户余额披露权限单独从数据库读取，关闭后不会因旧的 Key 缓存继续公开账户余额。查询保留现有实时额度缓存，不把尚未批量更新的数据库计数写回 Key 缓存。

## 验证

本地回归覆盖默认开关、显式关闭、旧客户端编辑、启停操作、旧表迁移、IP 白名单、过期 / 耗尽 / 禁用 Key、封禁账户，以及 Redis 实时额度领先于 SQL 批量记账时的余额查询。品牌界面已检查桌面深色、桌面浅色和手机布局，以及新建关闭 / 旧 Key 开启的提交值。

SQLite 迁移已在隔离测试中验证。2026-10-29 发布时，在私有备份 Key 表后完成生产 MySQL 增量迁移，并在候选与公网验证余额查询和权限开关。PostgreSQL 使用可移植的 GORM 字段和查询，本次未执行独立迁移测试。
