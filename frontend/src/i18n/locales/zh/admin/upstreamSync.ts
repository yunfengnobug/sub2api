export default {
  upstreamSync: {
    title: '上游同步',
    description: '从上游站点同步分组、账号、模型、定价与模型广场；所有对外文案需人工确认后才写入。',
    config: {
      title: '上游站点配置',
      baseUrl: '上游站点地址',
      email: '上游登录邮箱',
      password: '上游登录密码',
      passwordKept: '已保存，留空则不修改',
      passwordPlaceholder: '留空表示保留已保存的密码',
      markup: '加价倍率',
      markupHint: '本地售价 = 上游成本 × 该倍率，必须大于 1，否则会亏本。',
      save: '保存配置',
      saved: '配置已保存',
      saveFailed: '保存失败',
      loadFailed: '读取配置失败',
      testing: '测试中...',
      test: '测试连接',
      testOk: '连接成功',
      balance: '余额',
      keys: '个密钥',
      groups: '个分组'
    },
    actions: {
      title: '同步操作',
      hint: '先拉取差异，再按需同步；一键同步会同时写入分组、账号、模型与定价。',
      preview: '拉取差异',
      syncGroups: '同步分组',
      syncAccounts: '同步账号',
      syncModels: '同步模型',
      syncPricing: '同步定价',
      refreshPlaza: '刷新广场预览',
      syncAll: '一键同步',
      applying: '同步中...',
      plazaRefreshed: '已刷新模型广场预览（广场内容由渠道定价自动生成，无需单独写入）',
      create: '新增',
      update: '修改',
      unchanged: '无变化',
      unmapped: '未绑定',
      disable: '建议停用'
    },
    plan: {
      upstream: '上游',
      models: '个模型',
      empty: '暂无数据',
      loadFailed: '拉取上游差异失败'
    },
    tabs: {
      groups: '分组',
      accounts: '账号',
      models: '模型',
      pricing: '定价',
      plaza: '模型广场'
    },
    groups: {
      needsConfirm: '需确认文案',
      rate: '倍率',
      current: '当前',
      include: '纳入本次同步',
      target: '写入目标',
      skip: '跳过（暂不同步）',
      createNew: '新建分组',
      bindTo: '绑定到已有分组',
      confirmText: '确认名称与描述',
      confirmed: '文案已确认'
    },
    accounts: {
      matchedBy: '匹配方式',
      local: '本地账号',
      notCreated: '本地尚未创建',
      targetGroup: '目标分组',
      upstreamStatus: '上游状态'
    },
    models: {
      upstream: '上游模型',
      current: '本地模型',
      unchanged: '保持不变'
    },
    pricing: {
      changedModels: '个模型定价有变化',
      noChange: '定价无变化'
    },
    plaza: {
      public: '公开可见',
      hidden: '不公开',
      exclusive: '专属分组'
    },
    modal: {
      title: '确认对外文案',
      warning: '名称与描述会展示给客户，禁止出现上游域名、成本或倍率计算过程。上游原文仅供参考，默认不会写入。',
      name: '分组名称',
      description: '分组描述',
      regenerate: '按倍率重算价格文案',
      regenerateFailed: '生成价格文案失败',
      upstreamReference: '上游原文（仅供参考，不会自动写入）',
      exclusive: '设为专属分组（仅授权用户可见）',
      confirmCheck: '我已确认上述名称与描述可以展示给客户',
      needConfirmFirst: '还有 {count} 项文案需要确认'
    },
    result: {
      title: '同步结果',
      done: '同步完成',
      partialFailed: '有 {count} 项执行失败，请查看明细',
      failed: '同步失败'
    }
  }
}
