import { useRef, useState } from "react";
import { App, Button, Input, Modal, Space, Tag } from "antd";
import {
  ProTable,
  type ProColumns,
  type ProFormInstance,
} from "@ant-design/pro-components";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useAuth } from "../../app/providers/authContext";
import { useAttendancePermissions } from "../../features/attendance/hooks/useAttendancePermissions";
import { hasNavigableInspectionAction } from "../../features/attendance/hooks/hasNavigableInspectionAction";
import {
  resetStudentAccount,
  setStudentAccountStatus,
} from "../../features/student-accounts/api/studentAccountApi";
import {
  useStudentAccountOptions,
  useStudentAccounts,
} from "../../features/student-accounts/hooks/useStudentAccounts";
import type {
  StudentAccountClassOption,
  StudentAccountFilter,
  StudentAccountRow,
} from "../../entities/student-account/model/studentAccount";
import { ApiError } from "../../shared/api/httpClient";

type Operation = {
  kind: "ACTIVE" | "DISABLED" | "RESET";
  rows: StudentAccountRow[];
};
export function StudentAccountsPage() {
  const { user } = useAuth();
  const permissions = useAttendancePermissions();
  const allowed = (action: string) =>
    Boolean(
      user?.isSuperAdmin ||
        hasNavigableInspectionAction(permissions.data?.permissions, action),
    );
  const canManage = allowed("STUDENT_ACCOUNT_MANAGE"),
    canReset = allowed("STUDENT_ACCOUNT_RESET_PASSWORD");
  const [filter, setFilter] = useState<StudentAccountFilter>({
    page: 1,
    pageSize: 20,
  });
  const formRef = useRef<ProFormInstance | undefined>(undefined);
  const [selectedGradeId, setSelectedGradeId] = useState<string | undefined>();
  const [selectedMajorId, setSelectedMajorId] = useState<string | undefined>();
  const [selected, setSelected] = useState<StudentAccountRow[]>([]);
  const [operation, setOperation] = useState<Operation | null>(null);
  const [reason, setReason] = useState("");
  const [failure, setFailure] = useState("");
  const records = useStudentAccounts(filter),
    options = useStudentAccountOptions();
  const client = useQueryClient(),
    { message } = App.useApp();
  const mutation = useMutation({
    mutationFn: async (op: Operation) => {
      const targets = op.rows.map((row) => ({
        accountId: row.accountId,
        version: row.version,
      }));
      if (op.kind === "RESET")
        return resetStudentAccount(
          targets[0].accountId,
          targets[0].version,
          reason.trim(),
        );
      return setStudentAccountStatus(targets, op.kind, reason.trim());
    },
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: ["student-accounts"] });
      setOperation(null);
      setReason("");
      setSelected([]);
      message.success("操作已完成");
    },
    onError: (error) => {
      if (error instanceof ApiError && error.code === "VERSION_CONFLICT") {
        const index = Number(
          error.details
            .find((detail) => detail.code === "STALE_VERSION")
            ?.path.match(/^targets\[(\d+)\]$/)?.[1],
        );
        const stale = Number.isInteger(index)
          ? operation?.rows[index]
          : undefined;
        setOperation(null);
        setSelected([]);
        void client.invalidateQueries({ queryKey: ["student-accounts"] });
        message.error(
          stale
            ? `整批未执行：${stale.name}（${stale.studentNo}）的账号已变化，请刷新后重新选择`
            : "整批未执行：账号已变化，正在刷新，请重新选择",
        );
      } else
        setFailure(
          error instanceof ApiError ? error.message : "操作失败，请稍后重试",
        );
    },
  });
  const open = (kind: Operation["kind"], rows: StudentAccountRow[]) => {
    setFailure("");
    setReason("");
    setOperation({ kind, rows });
  };
  const choices = (values: { id: string; name: string }[] | undefined) =>
    (values ?? []).map((item) => ({ label: item.name, value: item.id }));
  const formatClassLabel = (item: StudentAccountClassOption) => {
    if (!item.grade) return item.name;
    const gradeLabel = item.grade.endsWith("级")
      ? item.grade
      : `${item.grade}级`;
    return `${item.name}（${gradeLabel}）`;
  };
  const availableMajors = (options.data?.majors ?? []).filter((item) => {
    if (!selectedGradeId) return true;
    if (Array.isArray(item.gradeIds)) {
      return item.gradeIds.includes(selectedGradeId);
    }
    return true;
  });
  const availableClasses = (options.data?.classes ?? []).filter((item) => {
    if (selectedGradeId && item.gradeId && item.gradeId !== selectedGradeId) {
      return false;
    }
    if (
      selectedMajorId &&
      (item.gradeId || item.majorId) &&
      item.majorId !== selectedMajorId
    ) {
      return false;
    }
    return true;
  });
  const classChoices = availableClasses.map((item) => ({
    label: formatClassLabel(item),
    value: item.id,
  }));
  const columns: ProColumns<StudentAccountRow>[] = [
    { title: "学号", dataIndex: "studentNo" },
    { title: "姓名", dataIndex: "name" },
    { title: "年级", dataIndex: "grade", search: false },
    {
      title: "年级",
      dataIndex: "gradeId",
      hideInTable: true,
      valueType: "select",
      fieldProps: {
        options: choices(options.data?.grades),
        loading: options.isPending,
        allowClear: true,
        showSearch: true,
        optionFilterProp: "label",
      },
    },
    { title: "专业", dataIndex: "major", search: false },
    {
      title: "专业",
      dataIndex: "majorId",
      hideInTable: true,
      valueType: "select",
      fieldProps: {
        options: choices(availableMajors),
        loading: options.isPending,
        allowClear: true,
        showSearch: true,
        optionFilterProp: "label",
      },
    },
    { title: "班级", dataIndex: "class", search: false },
    {
      title: "班级",
      dataIndex: "classId",
      hideInTable: true,
      valueType: "select",
      fieldProps: {
        options: classChoices,
        loading: options.isPending,
        allowClear: true,
        showSearch: true,
        optionFilterProp: "label",
      },
    },
    {
      title: "学籍状态",
      dataIndex: "enrollmentStatus",
      search: false,
      render: (_, row) => (
        <span>
          {row.studentEnabled ? row.enrollmentStatusLabel : "档案停用"}
        </span>
      ),
    },
    {
      title: "账号状态",
      dataIndex: "accountStatus",
      valueType: "select",
      valueEnum: {
        UNACTIVATED: { text: "未激活" },
        ACTIVE: { text: "启用" },
        DISABLED: { text: "禁用" },
      },
      render: (_, row) => (
        <Tag>
          {row.accountStatus === "ACTIVE"
            ? "启用"
            : row.accountStatus === "DISABLED"
              ? "禁用"
              : "未激活"}
        </Tag>
      ),
    },
    {
      title: "密码状态",
      dataIndex: "mustChangePassword",
      search: false,
      render: (_, row) =>
        row.accountId ? (row.mustChangePassword ? "需修改" : "正常") : "—",
    },
    {
      title: "激活时间",
      dataIndex: "activatedAt",
      search: false,
      render: (_, row) =>
        row.activatedAt
          ? new Date(row.activatedAt).toLocaleString("zh-CN")
          : "—",
    },
    {
      title: "最后登录",
      dataIndex: "lastLoginAt",
      search: false,
      render: (_, row) =>
        row.lastLoginAt
          ? new Date(row.lastLoginAt).toLocaleString("zh-CN")
          : "—",
    },
    {
      title: "操作",
      valueType: "option",
      render: (_, row) =>
        row.accountId ? (
          <Space>
            {canManage && (
              <Button
                type="link"
                onClick={() =>
                  open(row.accountStatus === "ACTIVE" ? "DISABLED" : "ACTIVE", [
                    row,
                  ])
                }
              >
                {row.accountStatus === "ACTIVE" ? "禁用" : "启用"}
              </Button>
            )}
            {canReset && (
              <Button type="link" onClick={() => open("RESET", [row])}>
                重置密码
              </Button>
            )}
          </Space>
        ) : null,
    },
  ];
  return (
    <div className="admin-page">
      <div className="page-heading">
        <h1>学生账号管理</h1>
        <p>查看学生档案对应的账号状态，按授权管理账号。</p>
      </div>
      {options.isError && (
        <div role="alert">
          筛选选项读取失败，
          <Button type="link" onClick={() => void options.refetch()}>
            重试
          </Button>
        </div>
      )}
      {records.isError && (
        <div role="alert">
          账号列表读取失败，
          <Button type="link" onClick={() => void records.refetch()}>
            重试
          </Button>
        </div>
      )}
      {!records.isError && (
        <ProTable<StudentAccountRow>
          rowKey="studentId"
          formRef={formRef}
          columns={columns}
          dataSource={records.data?.items}
          loading={records.isPending}
          search={{ labelWidth: "auto" }}
          form={{
            onValuesChange: (changed, all) => {
              if (!("gradeId" in changed) && !("majorId" in changed)) return;
              const nextGradeId = all.gradeId as string | undefined;
              let nextMajorId = all.majorId as string | undefined;
              const nextClassId = all.classId as string | undefined;
              const patch: Record<string, undefined> = {};

              if ("gradeId" in changed && nextMajorId && nextGradeId) {
                const major = (options.data?.majors ?? []).find(
                  (item) => item.id === nextMajorId,
                );
                if (
                  major &&
                  Array.isArray(major.gradeIds) &&
                  !major.gradeIds.includes(nextGradeId)
                ) {
                  nextMajorId = undefined;
                  patch.majorId = undefined;
                }
              }

              if (nextClassId) {
                const cls = (options.data?.classes ?? []).find(
                  (item) => item.id === nextClassId,
                );
                const gradeMismatch =
                  nextGradeId && cls?.gradeId && cls.gradeId !== nextGradeId;
                const majorMismatch =
                  nextMajorId &&
                  (cls?.gradeId || cls?.majorId) &&
                  cls.majorId !== nextMajorId;
                if (gradeMismatch || majorMismatch) {
                  patch.classId = undefined;
                }
              }

              if (Object.keys(patch).length > 0) {
                formRef.current?.setFieldsValue(patch);
              }
              setSelectedGradeId(nextGradeId);
              setSelectedMajorId(nextMajorId);
            },
          }}
          onSubmit={(values) => {
            setSelected([]);
            setFilter({ page: 1, pageSize: filter.pageSize, ...values });
          }}
          onReset={() => {
            setSelected([]);
            setSelectedGradeId(undefined);
            setSelectedMajorId(undefined);
            setFilter({ page: 1, pageSize: filter.pageSize });
          }}
          pagination={{
            current: filter.page,
            pageSize: filter.pageSize,
            total: records.data?.total,
            showSizeChanger: true,
            onChange: (page, pageSize) =>
              setFilter({ ...filter, page, pageSize }),
          }}
          rowSelection={
            canManage
              ? {
                  selectedRowKeys: selected.map((row) => row.studentId),
                  preserveSelectedRowKeys: true,
                  getCheckboxProps: (row) => ({ disabled: !row.accountId }),
                  onChange: (_, rows) => setSelected(rows),
                }
              : undefined
          }
          toolBarRender={() =>
            canManage
              ? [
                  <Button
                    key="enable"
                    disabled={!selected.length}
                    onClick={() => open("ACTIVE", selected)}
                  >
                    批量启用
                  </Button>,
                  <Button
                    key="disable"
                    disabled={!selected.length}
                    onClick={() => open("DISABLED", selected)}
                  >
                    批量禁用
                  </Button>,
                ]
              : []
          }
          scroll={{ x: 1300 }}
        />
      )}
      <Modal
        title={
          operation?.kind === "RESET"
            ? "重置学生密码"
            : operation?.kind === "ACTIVE"
              ? "启用学生账号"
              : "禁用学生账号"
        }
        open={!!operation}
        onCancel={() => {
          if (!mutation.isPending) setOperation(null);
        }}
        confirmLoading={mutation.isPending}
        onOk={() => {
          if (!reason.trim()) {
            setFailure("请填写操作原因");
            return;
          }
          if (operation) mutation.mutate(operation);
        }}
        okText="确认操作"
        cancelText="取消"
        destroyOnHidden
      >
        <p>
          本次选择 {operation?.rows.length ?? 0} 个账号，其中{" "}
          {operation?.kind === "RESET"
            ? operation.rows.length
            : (operation?.rows.filter(
                (row) => row.accountStatus !== operation.kind,
              ).length ?? 0)}{" "}
          个账号将变更。
          {operation?.kind === "RESET"
            ? "请先线下核验身份，重置后通过安全渠道当面交接默认密码，学生首次登录需改密。账号禁用状态保持不变。"
            : operation?.kind === "DISABLED"
              ? "禁用后该账号的所有会话立即失效。"
              : "启用不会恢复已失效会话。"}
        </p>
        <ul>
          {operation?.rows.map((row) => (
            <li key={row.studentId}>
              {row.name}（{row.studentNo}，
              {row.accountStatus === "ACTIVE" ? "启用" : "禁用"}）
            </li>
          ))}
        </ul>
        <label htmlFor="student-account-reason">操作原因</label>
        <Input.TextArea
          id="student-account-reason"
          value={reason}
          maxLength={255}
          onChange={(event) => setReason(event.target.value)}
        />
        {failure && <p role="alert">{failure}</p>}
      </Modal>
    </div>
  );
}
