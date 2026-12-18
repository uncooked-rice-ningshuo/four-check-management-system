import { DateRange } from "../features/records/DateRange";
import { ListState } from "../shared/ListState";
import { FilterGroup } from "../features/records/FilterGroup";
import { useLayoutEffect, useRef, useState } from "react";
import { PageHeader } from "../shared/PageHeader";
import { FilterSheet } from "../features/records/FilterSheet";
import { useSearchParams } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import {
  getRecords,
  statuses,
  type StudentRecord,
} from "../features/records/api";
import { ApplicationForm } from "../features/records/ApplicationForm";
import { Icon } from "../shared/Icon";
import { message } from "../shared/message";
import s from "../features/records/records.module.css";

function date(r: StudentRecord) {
  return new Date(r.occurredAt).toLocaleDateString("zh-CN", {
    timeZone: "Asia/Shanghai",
    year: "numeric",
    month: "long",
    day: "numeric",
    weekday: "short",
  });
}
function term(value: string) {
  const [year, name] = value.split(/\s*·\s*/);
  return name?.startsWith(year) ? name : value;
}
const knownTypes: Record<string, string> = { ATTENDANCE_RATE: "旷课", MORNING_ATTENDANCE: "早自习", EVENING_SELF_STUDY: "晚自习", LATE_RETURN: "晚归" };
const filters = {
  semesterId: "学期",
  weekName: "周次",
  inspectionTypeCode: "类型",
  progress: "进度",
};
export function Records() {
  const [params, setParams] = useSearchParams();
  const finalized = params.get("view") === "finalized";
  const setFinalized = (value: boolean) => setParams(value ? { view: "finalized" } : {}, { replace: true });
  const q = useQuery({
    queryKey: ["student", "records", finalized],
    queryFn: ({ signal }) => getRecords(signal, finalized),
    gcTime: 0,
    refetchOnWindowFocus: false,
  });
  const selected = params.get("item");
  const savedScroll = useRef<number | null>(null);
  const select = (id?: string) => {
    if (id) savedScroll.current = window.scrollY;
    setParams({ ...(finalized ? { view: "finalized" } : {}), ...(id ? { item: id } : {}) }, { replace: !id });
  };
  useLayoutEffect(() => {
    if (!selected && !q.isPending && savedScroll.current !== null) {
      window.scrollTo(0, savedScroll.current);
      savedScroll.current = null;
    }
  }, [selected, q.isPending]);
  const [publicCriteria, setPublicCriteria] = useState<Record<string, string>>({});
  const [finalCriteria, setFinalCriteria] = useState<Record<string, string>>({});
  const criteria = finalized ? finalCriteria : publicCriteria;
  const setCriteria = finalized ? setFinalCriteria : setPublicCriteria;
  const all = (q.data?.items ?? []).map((r) => ({
    ...r,
    progress: r.application ? statuses[r.application.status] : "未申请",
  }));
  const keys = (Object.keys(filters) as (keyof typeof filters)[]).filter(k => !finalized || k !== "progress");
  const calendar = q.data?.calendar ?? [];
  const semesterLabel = (id: string) =>
    term(calendar.find(t => t.semesterId === id)?.semesterName ?? "全部学期");
  const selectedFilters = {
    semesterId: calendar.find(t => t.currentSemester)?.semesterId,
    ...criteria,
  } as Record<string, string | undefined>;
  const [draft, setDraft] = useState<Record<string, string | undefined>>({});
  const weeks = calendar.filter(t => !draft.semesterId || t.semesterId === draft.semesterId)
    .flatMap(t => t.weeks);
  const options = {
    semesterId: calendar.map(t => t.semesterId),
    weekName: [...new Set(weeks)].sort((a,b) => a-b).map(w => `第${w}周`),
    inspectionTypeCode: [...new Set([...(finalized ? [] : Object.keys(knownTypes)), ...all.map(r => r.inspectionTypeCode)])],
    progress: ["未申请", ...new Set(Object.values(statuses))],
  };
  const matching = (values: typeof selectedFilters) =>
    all.filter((r) => keys.every((k) => !values[k] || values[k] === r[k]) &&
      (!finalized || ((!values.dateFrom || r.occurredAt.slice(0, 10) >= values.dateFrom) &&
        (!values.dateTo || r.occurredAt.slice(0, 10) <= values.dateTo))));
  const rows = matching(selectedFilters);
  const current = all.find((r) => r.id === selected);
  const extra = keys.filter((k) => k !== "semesterId" && selectedFilters[k]);
  return (
    <section className={s.page}>
      <PageHeader
        title={selected ? "记录详情" : "我的通报"}
        backLabel={selected ? "我的通报" : "首页"}
        back={selected ? () => select() : "/"}
      />
      {!selected && <div className={s.tabs} role="group" aria-label="记录类型"><button type="button" aria-pressed={!finalized} onClick={() => setFinalized(false)}>公示核对</button> <button type="button" aria-pressed={finalized} onClick={() => setFinalized(true)}>违纪记录</button></div>}
      {q.isError ? (
        <ListState error>
          {message(q.error)}{" "}
          <button onClick={() => void q.refetch()}>重试</button>
        </ListState>
      ) : q.isPending ? (
        <p role="status">正在读取记录…</p>
      ) : selected && !current ? (
        <p role="alert">
          记录已更新或当前不可见。
          <button onClick={() => select()}>返回列表</button>
        </p>
      ) : current ? (
        <div className={s.layout}>
          <section className={s.source} aria-label="记录信息">
            <strong>
              {current.inspectionTypeName}
              {!finalized && !!current.originalHours &&
                current.originalHours > 0 &&
                " · " + current.originalHours + " 学时"}
            </strong>
            <span>{current.weekName}</span>
            {finalized && current.effectiveAmount !== undefined && <p>计入 {current.effectiveAmount} {current.amountUnit}</p>}
            <dl>
              <dt>日期</dt>
              <dd>{date(current)}</dd>
              {!!current.periods.length && (
                <>
                  <dt>节次</dt>
                  <dd>第{current.periods.join("、")}节</dd>
                </>
              )}
              {current.courseName && (
                <>
                  <dt>课程</dt>
                  <dd>{current.courseName}</dd>
                </>
              )}
              {(current.classroom || current.dormitory) && (
                <>
                  <dt>地点</dt>
                  <dd>
                    {[current.classroom, current.dormitory]
                      .filter(Boolean)
                      .join(" · ")}
                  </dd>
                </>
              )}
              <dt>班级</dt>
              <dd>{current.className}</dd>
              <dt>学期</dt>
              <dd>{term(current.semesterName)}</dd>
            </dl>
          </section>
          {!finalized && <ApplicationForm
            key={[
              current.id,
              current.application?.version,
              current.application?.status,
            ].join("-")}
            record={current}
          />}
        </div>
      ) : (
        <>
          <div className={s.filters}>
            <div>
              <strong>
                {semesterLabel(selectedFilters.semesterId || "")}
              </strong>
              <small>
                {[
                  ...extra.map((k) => k === "inspectionTypeCode" ? (all.find(r => r.inspectionTypeCode === selectedFilters[k])?.inspectionTypeName ?? knownTypes[selectedFilters[k] || ""] ?? selectedFilters[k]) : selectedFilters[k]),
                  "共 " + rows.length + " 条",
                ].join(" · ")}
              </small>
            </div>
            <FilterSheet
              count={matching(draft).length}
              onOpen={() => setDraft(selectedFilters)}
              onReset={() => setDraft({})}
              onApply={() => setCriteria(Object.fromEntries(
                [...keys, ...(finalized ? ["dateFrom", "dateTo"] : [])].map(k => [k, draft[k] || ""]),
              ))}
            >
                    {finalized && <DateRange label="发生日期" from={draft.dateFrom} to={draft.dateTo} onChange={(dateFrom,dateTo)=>setDraft({...draft,dateFrom,dateTo})}/>}
                    {!q.data.calendar && <p role="alert">校历暂不可用，请稍后刷新。</p>}
                    {keys.filter(k => q.data.calendar || (k !== "semesterId" && k !== "weekName")).map((k) => (
                      <FilterGroup
                        key={k}
                        label={filters[k]}
                        value={draft[k] || ""}
                        options={options[k]}
                        format={k === "semesterId" ? semesterLabel : k === "inspectionTypeCode" ? v => all.find(r => r.inspectionTypeCode === v)?.inspectionTypeName ?? knownTypes[v] ?? v : undefined}
                        onSelect={(v) => setDraft(k === "semesterId" && v !== draft.semesterId
                          ? { ...draft, semesterId: v, weekName: "" }
                          : { ...draft, [k]: v })}
                      />
                    ))}
            </FilterSheet>
          </div>
          {all.length === 0 ? (
        <ListState>
          {finalized ? "暂无违纪记录" : q.data.published === false
            ? "暂未公示周通报"
            : "已公示的通报中暂无你的记录"}
        </ListState>
      ) : rows.length === 0 ? (
            <ListState>
              没有符合条件的记录{" "}
              <button onClick={() => setCriteria({ semesterId: "" })}>
                清空筛选
              </button>
            </ListState>
          ) : (
            <div className={s.list}>
              {rows.map((r) => (
                <button key={r.id} onClick={() => select(r.id)}>
                  <span className={s.info}>
                    <strong>
                      {r.inspectionTypeName} <small>{r.weekName}</small>
                    </strong>
                    <small>
                      {date(r)}
                      {r.periods.length > 0 && (
                        <span className={s.when}>
                          {" "}
                          · 第{r.periods.join("、")}节
                        </span>
                      )}
                    </small>
                    {r.courseName && <small>{r.courseName}</small>}
                    <small>
                      {[r.classroom, r.dormitory].filter(Boolean).join(" · ") ||
                        r.className}
                    </small>
                  </span>
                  <span>
                    {finalized ? "查看" : r.application
                      ? r.progress
                      : r.canApply
                        ? "可申请"
                        : "查看"}
                    <Icon name="next" />
                  </span>
                </button>
              ))}
            </div>
          )}
        </>
      )}
    </section>
  );
}
