export default {
  upstreamSync: {
    title: 'Upstream',
    description:
      'Connect an upstream here, then keep its groups, accounts, models, and prices in sync. Names shown to customers use the prefix only, and do not include the site address, cost, or markup formula. Later changes to customer-facing copy are written only after you confirm them.',
    config: {
      title: 'Upstream Site',
      baseUrl: 'Upstream base URL',
      baseUrlHint:
        'Enter the site root. Each platform’s API path is added automatically, and customer-facing group names do not include this address.',
      email: 'Upstream login email',
      password: 'Upstream password',
      passwordKept: 'saved, leave empty to keep',
      passwordPlaceholder: 'Leave empty to keep the saved password',
      markup: 'Markup',
      markupHint: 'Customer price = upstream list price × upstream group rate × this markup. Use 1 to sell at the list price. The channel keeps the list price.',
      recalculate: 'Preview with this markup',
      recalculating: 'Recalculating...',
      prefix: 'Upstream prefix',
      prefixHint:
        '2-12 letters, digits, underscores or hyphens. New group names are prefixed with [prefix] so multiple upstreams stay distinguishable.',
      name: 'Upstream name',
      nameHint:
        'Shown only in the admin upstream list. If empty, the admin note is used, then the site address. It is not written into customer-facing group names.',
      adminLabel: 'Admin note',
      adminLabelHint:
        'Shown only in the admin console, so you can tell upstreams apart. It is not part of the name or description customers see.',
      syncMode: 'Sync schedule',
      syncManual: 'Manual only',
      syncDaily: 'Daily',
      syncHourly: 'Hourly',
      autoApply: 'On the schedule, apply safe price, model, and key changes automatically',
      apiKeys: 'API keys',
      apiKeysHint:
        'One key per line. When the model plaza is off, these keys are used to discover models and groups. Leave this empty to keep the saved keys; a new list replaces them. Keys are never shown to customers.',
      apiKeysKept: '{count} saved, leave empty to keep them',
      addUpstream: 'Add upstream',
      deleteUpstream: 'Delete this upstream',
      deleted: 'Upstream deleted',
      deleteFailed: 'Failed to delete',
      save: 'Save settings',
      saved: 'Settings saved',
      saveFailed: 'Failed to save settings',
      loadFailed: 'Failed to load settings',
      testing: 'Testing...',
      test: 'Test connection',
      testOk: 'Connected',
      balance: 'balance',
      keys: 'keys',
      groups: 'groups',
      linksTitle: 'Mapped groups',
      linksHint: 'Filtered to the selected upstream. Adding the prefix also updates the name shown in the model plaza.',
      backfill: 'Add the prefix to groups that lack it',
      backfilling: 'Updating names...',
      noLinks: 'This upstream has no mapped groups yet.',
      missingPrefix: 'missing prefix',
      statusLine: 'Last sync {last}, next {next}. {safe} safe changes, {manual} waiting for confirmation.'
    },
    onboard: {
      open: 'Connect upstream',
      title: 'Connect upstream',
      description:
        'Enter the site address and either a login or API keys. The system discovers groups, models, and prices; after you confirm, it creates the prefixed groups and records them for sync.',
      apiKeysHint:
        'One key per line. When the model plaza is off, these keys discover models, and they can be used together with a login. Keys are stored and never shown to customers.',
      prefixPlaceholder: 'Leave empty to assign UP1, UP2, and so on',
      prefixHint: 'Appears at the start of customer-facing group names, for example [UP1] DeepSeek lane. Do not enter a domain.',
      adminLabelPlaceholder: 'Admins only; never shown to customers',
      discover: 'Discover groups and models',
      discovering: 'Discovering…',
      confirm: 'Confirm and create',
      confirming: 'Creating…',
      smoke: 'Check connectivity of new accounts after creation',
      resultTitle: 'Discovery',
      createdTitle: 'Creation result',
      groupColumn: 'Group name',
      actionColumn: 'Action',
      modelsColumn: 'Models',
      rateColumn: 'Target rate',
      summary: 'Prefix [{prefix}], markup {markup}. {groups} groups, {models} models, {keys} keys.',
      plazaOn: 'The model plaza is enabled.',
      plazaOff: 'The model plaza is off, so models were discovered from keys and groups.',
      pricingPending: 'Prices are pending review. Confirming will not write empty prices onto channels.',
      pricingChannels: 'Prices come from the list prices on usable channels.',
      pricingPlaza: 'Prices come from the model plaza list prices.',
      unnamed: 'Unnamed group',
      actionUnmapped: 'Create',
      actionUpdate: 'Update',
      actionUnchanged: 'Keep and check models',
      actionUnsupported: 'Skip (platform not supported)',
      actionDisable: 'Needs a person to confirm disabling',
      discoverFailed: 'Discovery failed. If the site address was already saved, close this window and retry from this page.',
      confirmFailed: 'Creation failed. Review the message above and try again.',
      groupLine: 'Group: {message}',
      accountLine: 'Account: {message}'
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
      applySafe: 'Apply safe changes',
      applyingSafe: 'Applying safe changes...',
      applying: 'Syncing...',
      plazaRefreshed: 'Plaza preview refreshed (the plaza is generated from channel pricing, nothing to write)',
      create: 'Create',
      update: 'Update',
      unchanged: 'Unchanged',
      unmapped: 'Unmapped',
      disable: 'Disable suggested',
      delete: 'Delete',
      missing: 'Watching',
      unsupported: 'Platform unsupported',
      skip: 'Skip',
      smokeTest: 'Smoke-test new accounts'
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
      confirmed: 'Text confirmed',
      impact:
        'Impact: {keys} bound key(s), {subs} subscription(s), {requests} request(s) in the last 30 days. Deleting directly invalidates keys and cascades subscriptions.',
      migrateTo: 'Migrate to',
      migrateNone: 'Select a migration target',
      noBinding: 'This group has no bound keys or subscriptions and can be deleted directly.'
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
      failed: 'Sync failed',
      smokeTitle: 'Smoke test',
      smokeOk: 'passed',
      smokeCost: 'This verification cost about ${cost}'
    }
  }
}
