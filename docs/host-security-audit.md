# 主机安全审计接入

新版控制台 **系统信息 → 主机安全审计** 展示 SSH 登录成功、登录失败以及 Fail2ban 的 SSH 封禁和解封事件。页面和 `GET /api/system-info/host-audit` 都需要现有的 Root 权限。

应用只读取 `SECURITY_AUDIT_SNAPSHOT_PATH` 指定的 JSON 文件。原始日志保留在宿主机，应用进程不需要读取系统日志、访问 Fail2ban 服务或执行系统命令。页面展示最近 7 天内可读取的最多 200 条 SSH 事件和 200 条 Fail2ban 事件。采集器读取有限的近期日志，实际范围取决于日志保留和事件量。

## 接入 Linux 宿主机

1. 把 `scripts/collect_host_audit.py` 安装在宿主机。例如 `/opt/yucore/collect_host_audit.py`，运行环境为 Python 3.8 或更高版本。
2. 选择应用可读的专用组，创建仅采集用户可写的快照目录。下面的 `yucore-audit` 替换为应用实际使用的读取组，目录的 setgid 位可使临时文件和替换后的快照继承该组。

   ```sh
   install -d -o root -g yucore-audit -m 2750 /var/lib/yucore-host-audit
   /usr/bin/python3 /opt/yucore/collect_host_audit.py --output /var/lib/yucore-host-audit/snapshot.json
   ```

3. 用现有调度器每分钟运行一次同一命令。采集用户须能读系统 journal 和 Fail2ban 日志。脚本将快照写为 `0640` 并原子替换它。
4. 把 `SECURITY_AUDIT_SNAPSHOT_PATH` 设置为应用从自身运行环境能读取的绝对路径。容器部署时将快照目录整体只读挂载进去，并让应用进程拥有该目录对应的读组；单独绑定快照文件会使轮换后的新文件不可见。

脚本从 systemd journal 读取 OpenSSH 的认证结果，默认从 `/var/log/fail2ban.log` 和上一份轮换文件读取 Fail2ban 事件。实例使用其他日志文件时传 `--fail2ban-log /path/to/file`，使用 journal 时传 `--fail2ban-journal`。自定义 SSH jail 名称可用 `--jail NAME` 添加。客户端端口来自认证记录，只有能够从同一 SSH 进程的连接记录关联到服务端端口时才会显示服务端端口。

登录使用原有鉴权。接入前页面显示未连接。快照缺失、某个日志来源不可读和快照超过 5 分钟未更新会显示各自的状态。SSH 白名单、触发阈值、封禁时长和日志保留由宿主机继续管理。

## SSH 登录归档和清理

主机安全审计可独立展示逐条 SSH 认证结果，按北京时间日期、来源 IP 和成功或失败筛选。防火墙在认证之前拦截的流量没有 SSH 认证结果，不会出现在登录记录里。

在快照目录下创建 `history`，并创建单独的清理请求目录。用宿主机定时器运行 `scripts/archive_host_audit.py --archive /path/to/snapshot-directory/history --cleanup /path/to/cleanup-directory`。采集器首次读取仍保留的 SSH 日志，之后按系统 journal 游标续读。应用继续只读挂载快照目录；仅清理请求目录需要应用写权限，并须通过 `SECURITY_AUDIT_CLEANUP_PATH` 指定。

Root 账号在页面中选择保留起始日。所选日之前的记录马上从页面隐藏，采集器下次运行时删除对应的归档文件。原始 systemd 日志、当天及之后的记录、Fail2ban 和防火墙规则不受影响。

可将可信 SSH 来源填入 `SECURITY_AUDIT_HIDE_PORTS_FOR`（以逗号或空格分隔）。后台仍显示这些来源的认证结果，但不返回客户端或服务端口。其他来源仍显示日志中已有的端口。调整可信来源时同步更新此设置；它只影响后台返回的数据。
