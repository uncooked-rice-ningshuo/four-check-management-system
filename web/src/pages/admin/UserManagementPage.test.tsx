import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { App as AntdApp } from 'antd'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { UserManagementPage } from './UserManagementPage'

const getUsersMock = vi.fn()
const getCatalogsMock = vi.fn()
const getPermissionRulesMock = vi.fn()
const updateUserMock = vi.fn()
const assignUserRoleMock = vi.fn()
const createUserMock = vi.fn()
const updateUserStatusMock = vi.fn()
const resetUserPasswordMock = vi.fn()

vi.mock('../../shared/api/adminApi', () => ({
  getUsers: () => getUsersMock(),
  getCatalogs: () => getCatalogsMock(),
  getPermissionRules: (accountId: string) => getPermissionRulesMock(accountId),
  updateUser: (id: string, input: unknown) => updateUserMock(id, input),
  assignUserRole: (input: unknown) => assignUserRoleMock(input),
  createUser: (input: unknown) => createUserMock(input),
  updateUserStatus: (id: string, status: string, version: number) => updateUserStatusMock(id, status, version),
  resetUserPassword: (id: string, version: number) => resetUserPasswordMock(id, version),
}))

vi.mock('./PermissionDetailPage', () => ({
  PermissionDetailDrawer: () => null,
}))

const usersFixture = [
  {
    accountId: '9a5f7caa-331b-4d92-afea-7b7aa004679f',
    loginName: '2505030213',
    studentNo: '2505030213',
    name: '贺云飞',
    status: 'ACTIVE' as const,
    systemRole: 'MEMBER' as const,
    isSuperAdmin: false,
    mustChangePassword: false,
    version: 3,
    departmentId: 'dept-1',
    departmentIds: ['dept-1'],
    organizationRoleId: 'role-deputy',
  },
  {
    accountId: 'dfd9463a-3dc4-425a-b198-2e9de2d0003c',
    loginName: '2505050329',
    studentNo: '2505050329',
    name: '胡梓霞',
    status: 'ACTIVE' as const,
    systemRole: 'MEMBER' as const,
    isSuperAdmin: false,
    mustChangePassword: false,
    version: 3,
    departmentId: 'dept-1',
    departmentIds: ['dept-1'],
    organizationRoleId: 'role-deputy',
  },
]

const catalogsFixture = {
  departments: [{ id: 'dept-1', code: 'GRADE2', name: '大二年级部', enabled: true }],
  organizationRoles: [
    { id: 'role-deputy', code: 'DEPUTY', name: '部门副部长', enabled: true },
    { id: 'role-member', code: 'MEMBER', name: '部门委员', enabled: true },
  ],
  inspectionTypes: [],
}

function renderPage() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <AntdApp>
        <UserManagementPage />
      </AntdApp>
    </QueryClientProvider>,
  )
}

describe('UserManagementPage', () => {
  beforeEach(() => {
    getUsersMock.mockReset()
    getCatalogsMock.mockReset()
    getPermissionRulesMock.mockReset()
    updateUserMock.mockReset()
    assignUserRoleMock.mockReset()
    createUserMock.mockReset()
    updateUserStatusMock.mockReset()
    resetUserPasswordMock.mockReset()

    getUsersMock.mockResolvedValue(usersFixture)
    getCatalogsMock.mockResolvedValue(catalogsFixture)
    getPermissionRulesMock.mockResolvedValue([])
    updateUserMock.mockImplementation(async (id: string, input: { studentNo: string; name: string; systemRole: 'ADMIN' | 'MEMBER'; version: number }) => ({
      id,
      loginName: input.studentNo,
      studentNo: input.studentNo,
      name: input.name,
      systemRole: input.systemRole,
      status: 'ACTIVE',
      isSuperAdmin: false,
      mustChangePassword: false,
      version: input.version + 1,
    }))
    assignUserRoleMock.mockResolvedValue(undefined)
  })

  it('populates the current user instead of stale values when switching edited users', async () => {
    renderPage()

    await screen.findByText('贺云飞')
    await screen.findByText('胡梓霞')

    const editButtons = screen.getAllByRole('button', { name: '编辑' })
    expect(editButtons.length).toBeGreaterThanOrEqual(2)

    fireEvent.click(editButtons[0])

    await waitFor(() => {
      expect(screen.getByLabelText('学号/登录账号')).toHaveValue('2505030213')
      expect(screen.getByLabelText('姓名')).toHaveValue('贺云飞')
    })

    fireEvent.click(screen.getByRole('button', { name: /取\s*消/ }))
    await waitFor(() => {
      expect(screen.queryByRole('dialog', { name: '编辑用户' })).not.toBeInTheDocument()
    })

    fireEvent.click(editButtons[1])

    await waitFor(() => {
      expect(screen.getByLabelText('学号/登录账号')).toHaveValue('2505050329')
      expect(screen.getByLabelText('姓名')).toHaveValue('胡梓霞')
    })

    fireEvent.click(screen.getByRole('button', { name: /确\s*定/ }))

    await waitFor(() => {
      expect(updateUserMock).toHaveBeenCalledTimes(1)
    })
    expect(updateUserMock).toHaveBeenCalledWith(
      'dfd9463a-3dc4-425a-b198-2e9de2d0003c',
      expect.objectContaining({
        studentNo: '2505050329',
        name: '胡梓霞',
        version: 3,
      }),
    )
  })
})
