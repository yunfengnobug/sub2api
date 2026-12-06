export default {
  upstreamSync: {
    title: 'Upstream Sync',
    description:
      'Sync groups, accounts, models, pricing and the model plaza from an upstream site. Customer-facing text is only written after manual confirmation.',
    config: {
      title: 'Upstream Site',
      baseUrl: 'Upstream base URL',
      email: 'Upstream login email',
      password: 'Upstream password',
      passwordKept: 'saved, leave empty to keep',
      passwordPlaceholder: 'Leave empty to keep the saved password',
      markup: 'Markup',
      markupHint: 'Local price = upstream cost × markup. It must be greater than 1, otherwise you lose money.',
      save: 'Save settings',
      saved: 'Settings saved',
      saveFailed: 'Failed to save settings',
      loadFailed: 'Failed to load settings',
      testing: 'Testing...',
      test: 'Test connection',
      testOk: 'Connected',
      balance: 'balance',
      keys: 'keys',
      groups: 'groups'
    },
    actions: {
      title: 'Sync Actions',
      hint: 'Fetch the diff first, then sync what you need. Sync all writes groups, accounts, models and pricing together.',
      preview: 'Fetch diff',
      syncGroups: 'Sync groups',
      syncAccounts: 'Sync accounts',
      syncModels: 'Sync models',
      syncPricing: 'Sync pricing',
      refreshPlaza: 'Refresh plaza preview',
      syncAll: 'Sync all',
      applying: 'Syncing...',
      plazaRefreshed: 'Plaza preview refreshed (the plaza is generated from channel pricing, nothing to write)',
      create: 'Create',
      update: 'Update',
      unchanged: 'Unchanged',
      unmapped: 'Unmapped',
      disable: 'Disable suggested'
    },
    plan: {
      upstream: 'Upstream',
      models: 'models',
      empty: 'No data',
      loadFailed: 'Failed to fetch upstream diff'
    },
    tabs: {
      groups: 'Groups',
      accounts: 'Accounts',
      models: 'Models',
      pricing: 'Pricing',
      plaza: 'Model plaza'
    },
    groups: {
      needsConfirm: 'Text confirmation required',
      rate: 'Rate',
      current: 'current',
      include: 'Include in this sync',
      target: 'Write target',
      skip: 'Skip for now',
      createNew: 'Create new group',
      bindTo: 'Bind to existing group',
      confirmText: 'Confirm name and description',
      confirmed: 'Text confirmed'
    },
    accounts: {
      matchedBy: 'Matched by',
      local: 'Local account',
      notCreated: 'Not created locally',
      targetGroup: 'Target group',
      upstreamStatus: 'Upstream status'
    },
    models: {
      upstream: 'Upstream models',
      current: 'Local models',
      unchanged: 'unchanged'
    },
    pricing: {
      changedModels: 'models with pricing changes',
      noChange: 'No pricing changes'
    },
    plaza: {
      public: 'Public',
      hidden: 'Hidden',
      exclusive: 'Exclusive group'
    },
    modal: {
      title: 'Confirm customer-facing text',
      warning:
        'Name and description are visible to customers. Upstream domains, costs and multiplier math must never appear. Upstream text is reference only and is never written automatically.',
      name: 'Group name',
      description: 'Group description',
      regenerate: 'Recalculate price text by markup',
      regenerateFailed: 'Failed to generate price text',
      upstreamReference: 'Upstream text (reference only, never written automatically)',
      exclusive: 'Mark as exclusive group (visible to authorized users only)',
      confirmCheck: 'I confirm the name and description above can be shown to customers',
      needConfirmFirst: '{count} item(s) still need text confirmation'
    },
    result: {
      title: 'Sync result',
      done: 'Sync completed',
      partialFailed: '{count} item(s) failed, see details',
      failed: 'Sync failed'
    }
  }
}
