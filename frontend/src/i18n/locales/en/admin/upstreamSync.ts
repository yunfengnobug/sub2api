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
      markupHint: 'Customer price = upstream list price × upstream group rate × this markup. Use 1 to sell at the list price. The channel keeps the list price.',
      recalculate: 'Preview with this markup',
      recalculating: 'Recalculating...',
      prefix: 'Upstream prefix',
      prefixHint:
        '2-12 letters, digits, underscores or hyphens. New group names are prefixed with [prefix] so multiple upstreams stay distinguishable.',
      name: 'Upstream name',
      nameHint: 'Leave empty to use the upstream domain',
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
