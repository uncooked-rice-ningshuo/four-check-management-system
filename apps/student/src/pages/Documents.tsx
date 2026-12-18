import { DateRange } from "../features/records/DateRange";
import { ListState } from "../shared/ListState";
import { Button } from "@base-ui/react/button";
import { Input } from "@base-ui/react/input";
import { FilterSheet } from "../features/records/FilterSheet";
import { FilterGroup } from "../features/records/FilterGroup";
import { Icon } from "../shared/Icon";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link, useLocation, useParams } from "react-router-dom";
import {
  listDocuments,
  manifest,
  pageImage,
  type DocumentKind,
} from "../features/documents/api";
import {
  emptyFilters,
  filterDocuments,
  type DocumentFilters,
} from "../features/documents/filter";
import { PageHeader } from "../shared/PageHeader";
import { message } from "../shared/message";
import s from "./documents.module.css";
const titles: Record<DocumentKind, string> = {
  reports: "通报公示",
  disciplines: "处分公示",
  "my-disciplines": "我的处分",
};
export function Documents({ kind }: { kind: DocumentKind }) {
  const { id } = useParams();
  const location = useLocation();
  const [filters, setFilters] = useState<DocumentFilters>(emptyFilters);
  const [draft, setDraft] = useState<DocumentFilters>(emptyFilters);
  const savedScroll = useRef<number | null>(null);
  const q = useQuery({
    queryKey: ["documents", kind],
    queryFn: ({ signal }) => listDocuments(kind, signal),
    enabled: !id,
    gcTime: 0,
  });
  useLayoutEffect(() => {
    if (!id && !q.isPending && savedScroll.current !== null) {
      window.scrollTo(0, savedScroll.current);
      savedScroll.current = null;
    }
  }, [id, q.isPending]);
  const base =
    kind === "my-disciplines"
      ? "/my-disciplines"
      : `${location.pathname.startsWith("/public/") ? "/public" : ""}/${kind}`;
  if (id) return <Reader kind={kind} id={id} base={base} />;
  const items = q.data ?? [];
  const filtered = filterDocuments(items, kind, filters);
  const update = (key: keyof DocumentFilters, value: string) =>
    setDraft((current) => ({ ...current, [key]: value }));
  const options = (values: string[]) =>
    [...new Set(values.filter(Boolean))].sort();
  return (
    <section className={s.page}>
      <PageHeader title={titles[kind]} backLabel="首页" back="/" />
      <div className={s.summary}>
        <div>
          <strong>{filters.term || "全部学期"}</strong>
          {q.data && (
            <small>
              共 {filtered.length} 份
              {Object.values(filters).some(Boolean) && " · 已筛选"}
            </small>
          )}
        </div>
        <FilterSheet
          count={filterDocuments(items, kind, draft).length}
          onOpen={() => setDraft(filters)}
          onReset={() => setDraft(emptyFilters)}
          onApply={() => setFilters(draft)}
        >
          {kind !== "reports" && (
            <Input
              className={s.search}
              aria-label="字号或标题"
              placeholder="搜索字号或标题"
              type="search"
              value={draft.search}
              onChange={(e) => update("search", e.target.value)}
            />
          )}
          <FilterGroup
            label="学期"
            options={options(items.map((i) => i.semesterName)).reverse()}
            value={draft.term}
            onSelect={(v) => update("term", v)}
          />
          {kind === "reports" ? (
            <>
              <FilterGroup
                label="周次"
                options={[
                  ...new Set(items.map((i) => i.weekNo).filter(Boolean)),
                ]
                  .sort((a, b) => a - b)
                  .map(String)}
                format={(v) => "第" + v + "周"}
                value={draft.week}
                onSelect={(v) => update("week", v)}
              />
              <FilterGroup
                label="状态"
                options={["checking", "finalized"]}
                format={(v) => (v === "checking" ? "核对中" : "已定稿")}
                value={draft.status}
                onSelect={(v) => update("status", v)}
              />
            </>
          ) : (
            <>
              <FilterGroup
                label="发文年份"
                options={options(
                  items.map((i) => i.date.slice(0, 4)),
                ).reverse()}
                value={draft.year}
                onSelect={(v) => update("year", v)}
              />
              <FilterGroup
                label="类型"
                options={options(items.map((i) => i.typeName))}
                value={draft.type}
                onSelect={(v) => update("type", v)}
              />
            </>
          )}
          <DateRange
            label={kind === "reports" ? "公示日期" : "发文日期"}
            from={draft.from}
            to={draft.to}
            onChange={(from, to) => setDraft({ ...draft, from, to })}
          />
        </FilterSheet>
      </div>
      {q.isPending ? (
        <p role="status">正在读取…</p>
      ) : q.isError ? (
        <ListState error>
          {" "}
          {message(q.error)}{" "}
          <Button onClick={() => void q.refetch()}>重试</Button>
        </ListState>
      ) : filtered.length ? (
        <div className={s.list}>
          {filtered.map((i) => (
            <Link
              key={i.id}
              to={`${base}/${encodeURIComponent(i.id)}`}
              onClick={() => {
                savedScroll.current = window.scrollY;
              }}
            >
              <span className={kind === "reports" ? s.blue : s.red}>
                <Icon name="records" />
              </span>
              <div>
                <strong>{i.title}</strong>
                <small>
                  {[
                    i.semesterName,
                    i.weekNo ? `第${i.weekNo}周` : "",
                    i.number,
                    i.date,
                  ]
                    .filter(Boolean)
                    .join(" · ")}
                </small>
              </div>
              {kind === "reports" ? (
                <span className={i.finalized ? s.done : s.pending}>
                  {i.finalized ? "已定稿" : "核对中"}
                </span>
              ) : (
                <Icon name="next" />
              )}
            </Link>
          ))}
        </div>
      ) : (
        <ListState>暂无符合条件的公示。</ListState>
      )}
    </section>
  );
}
function ImagePage({
  kind,
  id,
  version,
  page,
  rotation,
  scale,
  refresh,
}: {
  kind: DocumentKind;
  id: string;
  version: string;
  page: number;
  rotation: number;
  scale: number;
  refresh: () => void;
}) {
  const container = useRef<HTMLDivElement>(null);
  const img = useRef<HTMLImageElement>(null);
  const [visible, setVisible] = useState(false);
  const [broken, setBroken] = useState(false);
  const [ratio, setRatio] = useState(kind === "reports" ? 1.414 : 0.707);
  useEffect(() => {
    const element = container.current;
    if (!element) return;
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) setVisible(true);
      },
      { rootMargin: "800px" },
    );
    observer.observe(element);
    return () => observer.disconnect();
  }, []);
  const q = useQuery({
    queryKey: ["document-page", kind, id, version, page],
    queryFn: ({ signal }) => pageImage(kind, id, version, page, signal),
    enabled: visible,
    gcTime: 0,
    retry: false,
  });
  useEffect(() => {
    if (!q.data || !img.current) return;
    const element = img.current;
    const value = URL.createObjectURL(q.data);
    element.src = value;
    return () => {
      element.removeAttribute("src");
      URL.revokeObjectURL(value);
    };
  }, [q.data]);
  const sideways = rotation % 180 !== 0;
  return (
    <div ref={container} id={`document-page-${page}`} className={s.imagePage}>
      {q.isError || broken ? (
        <ListState error>
          {" "}
          页面加载失败{" "}
          <Button
            onClick={() => {
              setBroken(false);
              void q.refetch();
            }}
          >
            重试
          </Button>{" "}
          <Button onClick={refresh}>刷新文书</Button>
        </ListState>
      ) : (
        <div
          className={s.imageBox}
          style={{
            width: `${scale * 100}%`,
            maxWidth: `${scale * ((sideways ? 1 / ratio : ratio) > 1 ? 1220 : 830)}px`,
            aspectRatio: sideways ? 1 / ratio : ratio,
          }}
        >
          <img
            ref={img}
            alt={`第 ${page} 页`}
            onError={() => setBroken(true)}
            onLoad={(e) =>
              setRatio(
                e.currentTarget.naturalWidth / e.currentTarget.naturalHeight,
              )
            }
            style={{
              width: sideways ? `${100 / ratio}%` : "100%",
              transform: `translate(-50%, -50%) rotate(${rotation}deg)`,
            }}
          />
        </div>
      )}
    </div>
  );
}
function Reader({
  kind,
  id,
  base,
}: {
  kind: DocumentKind;
  id: string;
  base: string;
}) {
  const [scale, setScale] = useState(1),
    [rotation, setRotation] = useState(0),
    [page, setPage] = useState("1");
  const [current, setCurrent] = useState(1);
  const [editing, setEditing] = useState(false);
  const pages = useRef<HTMLDivElement>(null);
  function trackPage() {
    const node = pages.current;
    if (!node) return;
    const center = node.scrollTop + node.clientHeight / 2;
    for (const [index, item] of Array.from(node.children).entries()) {
      if (
        item instanceof HTMLElement &&
        item.offsetTop + item.offsetHeight >= center
      ) {
        setCurrent(index + 1);
        break;
      }
    }
  }
  const [fullscreen, setFullscreen] = useState(false);
  const [fullscreenError, setFullscreenError] = useState("");
  const reader = useRef<HTMLElement>(null);
  useEffect(() => {
    const update = () =>
      setFullscreen(document.fullscreenElement === reader.current);
    document.addEventListener("fullscreenchange", update);
    return () => document.removeEventListener("fullscreenchange", update);
  }, []);
  async function toggleFullscreen() {
    try {
      if (document.fullscreenElement === reader.current)
        await document.exitFullscreen();
      else if (reader.current?.requestFullscreen)
        await reader.current.requestFullscreen();
      else throw new Error("unsupported");
      setFullscreenError("");
    } catch {
      setFullscreenError("当前浏览器无法全屏，可继续缩放阅读。");
    }
  }
  const q = useQuery({
    queryKey: ["document-preview", kind, id],
    queryFn: ({ signal }) => manifest(kind, id, signal),
    gcTime: 0,
    retry: false,
  });
  return (
    <div className={s.reader}>
      <PageHeader title="阅读公示" backLabel={titles[kind]} back={base} />
      {q.isPending ? (
        <p role="status">正在准备文书…</p>
      ) : q.isError ? (
        <ListState error>
          {" "}
          {message(q.error)}{" "}
          <Button onClick={() => void q.refetch()}>重试</Button>
        </ListState>
      ) : (
        <>
          <section className={s.viewer} ref={reader} aria-label="文书预览">
            <div className={s.toolbar}>
              <Button
                className={s.fullscreen}
                aria-label={fullscreen ? "退出全屏" : "全屏"}
                onClick={() => void toggleFullscreen()}
              >
                <Icon name={fullscreen ? "collapse" : "expand"} />
              </Button>
              <Button
                onClick={() => setScale((v) => Math.max(0.5, v - 0.25))}
                aria-label="缩小"
              >
                −
              </Button>
              <span className={s.zoom}>{Math.round(scale * 100)}%</span>
              <Button
                onClick={() => setScale((v) => Math.min(2, v + 0.25))}
                aria-label="放大"
              >
                ＋
              </Button>
              <Button
                aria-label="旋转"
                onClick={() => setRotation((v) => (v + 90) % 360)}
              >
                <Icon name="rotate" />
              </Button>
              <form
                className={s.jump}
                onSubmit={(e) => {
                  e.preventDefault();
                  const target = Math.max(
                    1,
                    Math.min(
                      q.data.pageCount,
                      Math.trunc(Number(page)) || current,
                    ),
                  );
                  const node = pages.current;
                  const item = node?.children[target - 1];
                  if (node && item instanceof HTMLElement)
                    node.scrollTop = item.offsetTop;
                  setEditing(false);
                  setCurrent(target);
                }}
              >
                <Input
                  aria-label="页码"
                  type="number"
                  inputMode="numeric"
                  min="1"
                  max={q.data.pageCount}
                  value={editing ? page : String(current)}
                  onFocus={(e) => {
                    setEditing(true);
                    setPage(String(current));
                    e.currentTarget.select();
                  }}
                  onChange={(e) => {
                    setEditing(true);
                    setPage(e.target.value);
                  }}
                />
                <span>/ {q.data.pageCount}</span>
                <Button type="submit" aria-label="跳转">
                  <Icon name="jump" />
                </Button>
              </form>
            </div>
            {fullscreenError && <p role="alert">{fullscreenError}</p>}
            <div ref={pages} className={s.pages} onScroll={trackPage}>
              {Array.from({ length: q.data.pageCount }, (_, i) => (
                <ImagePage
                  key={`${q.data.version}-${i}`}
                  kind={kind}
                  id={id}
                  version={q.data.version}
                  page={i + 1}
                  rotation={rotation}
                  scale={scale}
                  refresh={() => void q.refetch()}
                />
              ))}
            </div>
          </section>
        </>
      )}
    </div>
  );
}
