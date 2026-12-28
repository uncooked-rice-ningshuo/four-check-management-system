export const quickActions = [
  { path: 'new', label: '录入记录', permission: 'canEnter' },
  { path: 'records', label: '我的记录', permission: 'canView' },
  { path: 'submit', label: '待提交', permission: 'canSubmit' },
  { path: 'submissions', label: '我的提交', permission: 'canReadBatches' },
] as const
