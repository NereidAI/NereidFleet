// Copyright (C) 2026 NereidAI
// SPDX-License-Identifier: Apache-2.0

// 中文 UI 字符串。
export default {
  nav: {
    dashboard: "仪表盘",
    devices: "设备",
    jobs: "任务",
    workSets: "工作集",
    profile: "个人资料",
    settings: "设置",
    help: "帮助",
    signOut: "退出登录",
    signIn: "登录",
  },
  common: {
    version: "版本",
    search: "搜索",
    backend: "后端",
    online: "在线",
    offline: "离线",
    yes: "是",
    no: "否",
    expand: "展开",
    collapse: "收起",
    refresh: "刷新",
    empty: "暂无数据",
    actions: "操作",
    total: "共 {{total}} 条",
    all: "全部",
  },
  pages: {
    login: {
      title: "登录 NereidFleet",
      body:
        "NereidSphere 是整个套件唯一的登录入口。Fleet 通过一次性 NS 票据换取本地会话。",
      button: "使用 NereidSphere 登录",
    },
    dashboard: {
      devices: "设备",
      jobs: "任务",
      workSets: "工作集",
      liveDevices: "在线设备",
      recentJobs: "最近任务",
    },
    devices: {
      id: "ID",
      name: "名称",
      class: "类别",
      zone: "区域",
      status: "状态",
      battery: "电量",
      capabilities: "能力",
      enabled: "启用",
      empty: "暂无注册设备",
      searchPlaceholder: "按 ID、名称、区域或能力搜索设备",
      filterClass: "类别",
      filterStatus: "状态",
      filterZone: "区域",
    },
    jobs: {
      createTitle: "创建任务",
      jobType: "任务类型",
      robot: "机器人",
      params: "参数（JSON）",
      paramsHint: "参数会按 JobType schema 校验。",
      create: "创建任务",
      id: "ID",
      state: "状态",
      type: "类型",
      target: "目标",
      created: "创建时间",
      cancel: "取消",
      cancelRequested: "已请求取消",
      empty: "暂无任务",
      createdOk: "任务已创建",
      cancelOk: "已请求取消",
      failed: "请求失败",
      searchPlaceholder: "按 ID、类型或目标机器人搜索任务",
      filterState: "状态",
      filterType: "类型",
    },
    workSets: {
      createTitle: "创建工作集",
      name: "名称",
      destination: "目的地",
      minBattery: "最低电量 %",
      requiredCapabilities: "所需能力",
      addItem: "添加条目",
      removeItem: "移除",
      create: "分配工作集",
      id: "ID",
      state: "状态",
      allocator: "分配器",
      selected: "选中设备",
      jobs: "任务",
      candidates: "候选设备",
      score: "得分",
      reasons: "拒绝原因",
      empty: "暂无工作集",
      createdOk: "工作集已分配",
      failed: "分配失败",
      item: "条目",
      searchPlaceholder: "按 ID、名称或选中设备搜索工作集",
      filterState: "状态",
    },
    profile: {
      subject: "主体 (sub)",
      email: "邮箱",
      username: "用户名",
      name: "姓名",
      roles: "角色",
      authMode: "认证模式",
    },
    settings: {
      authMode: "认证模式",
      backend: "后端",
      version: "版本",
      sso: "SSO",
      ssoBody:
        "NereidSphere 票据模式（模式 1）。通过 SSO_MODE=ns、NS_BASE_URL、NS_CLIENT_ID、NS_CLIENT_SECRET、NEREIDFLEET_SESSION_SECRET 配置。",
      language: "语言",
      languageHint: "语言立即生效，并由当前浏览器记住。",
    },
    help: {
      searchPlaceholder: "搜索帮助…",
      noMatch: "没有匹配的帮助",
      backToList: "返回列表",
    },
    notFound: {
      title: "404",
      body: "请求的页面不存在。",
      home: "返回仪表盘",
    },
  },
  helpDocs: {
    dashboard: {
      title: "仪表盘",
      body: `# 仪表盘

设备、任务与工作集的舰队概览。计数来自平台账本；后端状态卡反映
GET /healthz。

通过左侧菜单打开设备、任务或工作集。所有已认证的 API 请求都携带
由 NereidSphere 票据换取的本地 HttpOnly 会话 cookie。`,
    },
    devices: {
      title: "设备",
      body: `# 设备

设备是权威的舰队账本条目：类别、区域、启用标志、电量、最近状态、
能力 profile 与规范化能力。确定性分配器依据声明的能力、快照与
活跃任务负载过滤候选设备。`,
    },
    jobs: {
      title: "任务",
      body: `# 任务

选择已注册的 JobType 与机器人即可创建任务。后端按 JobType schema
校验参数并下发 Goal 命令。对已下发/运行中的任务发起取消后进入
CANCEL_REQUESTED，直到执行事件确认 CANCELED。`,
    },
    "work-sets": {
      title: "工作集",
      body: `# 工作集

工作集将有序工作条目组合在一起，由确定性分配器
（fleet-allocator/v1.0.0）分配。每个条目生成一条 Assignment，
记录选中设备、候选得分与稳定的拒绝原因，并创建对应任务。
展开行可查看候选详情。`,
    },
    sso: {
      title: "SSO / 单点登录",
      body: `# SSO（NereidSphere 票据，模式 1）

NereidSphere 是唯一与 NereidIdentity 通信 OIDC 的组件。Fleet
信任 NS 票据：

1. 登录 -> NS /auth/enter/nereidfleet（必要时先做 OIDC 登录）。
2. NS 签发一次性、30 秒、受众绑定的票据。
3. Fleet 服务端验票，按需 JIT 建立本地用户，并设置签名的 HttpOnly
   产品会话 cookie。

Fleet 绝不信任浏览器传入的身份头。本地模式（SSO_MODE=local）
仅为开发 break-glass。`,
    },
  },
};
