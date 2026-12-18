import { Icon } from "../../shared/Icon";
import { sessionGuard } from "../auth/api";
import { useState, useEffect, useRef } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Button } from "@base-ui/react/button";
import { createIdempotencyKey } from "@four-check/utils";
import { message } from "../../shared/message";
import {
  prepareImage,
  checkImages,
  upload,
  readImage,
  statuses,
  submit,
  withdraw,
  type StudentRecord,
} from "./api";
import s from "./records.module.css";

function Picture({ blob }: { blob: Blob }) {
  const image = useRef<HTMLImageElement>(null);
  useEffect(() => {
    const src = URL.createObjectURL(blob);
    if (image.current) image.current.src = src;
    return () => URL.revokeObjectURL(src);
  }, [blob]);
  return <img alt="证明图片" ref={image} />;
}
function SubmittedImage({ id }: { id: string }) {
  const q = useQuery({
    queryKey: ["student", "image", id],
    queryFn: ({ signal }) => readImage(id, signal),
    gcTime: 0,
  });
  return q.data ? (
    <Picture blob={q.data} />
  ) : q.isError ? (
    <small>图片暂不可用</small>
  ) : (
    <small>读取图片中…</small>
  );
}

const progress = { PENDING: 1, APPROVED: 2, APPLIED: 3, PUBLISHED: 3, REJECTED: 0, WITHDRAWN: 0 };

export function ApplicationForm({ record: r }: { record: StudentRecord }) {
  const client = useQueryClient();
  const a = r.application;
  const partial = r.inspectionTypeCode === "ATTENDANCE_RATE";
  const [periods, setPeriods] = useState<number[]>(
    a?.periods.filter((p) => r.periods.includes(p)) ?? [],
  );
  const [description, setDescription] = useState(a?.description ?? "");
  const [kept,setKept]=useState(()=>a?.attachments.map(x=>x.id)??[])
 const copies=useRef(new Map<string,string>())
 const [files, setFiles] = useState<File[]>([]);
  const [error, setError] = useState("");
  const uploaded = useRef(new WeakMap<File, string>());
  const attempt = useRef({ body: "", key: "" });
  const [ensureSession] = useState(sessionGuard);
  const mutation = useMutation({
    mutationFn: async (action: "submit" | "withdraw") => {
      ensureSession();
      if (action === "withdraw" && a) return withdraw(a);
      const ids: string[] = [];
 for(const original of kept){
 ensureSession()
 let id=copies.current.get(original)
 if(!id){
 const proof=await readImage(original,new AbortController().signal)
 ensureSession()
 id=await upload(new File([proof],proof.type==='image/png'?'proof.png':'proof.jpg',{type:proof.type}))
 copies.current.set(original,id)
 }
 ids.push(id)
 }
      for (const file of files) {
        ensureSession();
        let id = uploaded.current.get(file);
        if (!id) {
          const prepared = await prepareImage(file);
          ensureSession();
          id = await upload(prepared);
        }
        uploaded.current.set(file, id);
        ids.push(id);
      }
      const body = JSON.stringify([periods, description, ids]);
      if (attempt.current.body !== body)
        attempt.current = { body, key: createIdempotencyKey() };
      ensureSession();
      return submit(r, description, periods, ids, attempt.current.key);
    },
    onSuccess: () =>
      client.invalidateQueries({ queryKey: ["student", "records"] }),
  });
  const remaining=a?.originalPeriods?.filter(n=>!a.approvedPeriods?.includes(n))??[];
 const busy = mutation.isPending || mutation.isSuccess;
  const editable =
    r.canApply && (!a || a.status === "REJECTED" || a.status === "WITHDRAWN");
  return (
    <div className={s.sheet}>
      {a && (
        <section className={s.result}>
          <header className={s.receipt} data-state={a.status}>
            <h2>{statuses[a.status]}</h2>
            <time dateTime={a.submittedAt}>
              {new Date(a.submittedAt).toLocaleString("zh-CN", {timeZone:"Asia/Shanghai",hour12:false})} 提交
            </time>
            <svg aria-hidden="true" viewBox="0 0 96 80" fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round">
              <g transform="rotate(12 50 42)">
                <rect x="22" y="12" width="48" height="60" rx="7" fill="currentColor" opacity=".12" stroke="none"/>
                <rect x="16" y="8" width="48" height="60" rx="7" fill="white"/>
                <path d="M27 23h24M27 33h18M27 43h11" opacity=".65"/>
              </g>
              <circle cx="65" cy="51" r="18" fill="currentColor"/>
              <path stroke="white" strokeWidth="3" d={a.status==="PENDING"?"M65 41v11l7 4":progress[a.status]?"M57 51l6 6 10-12":"M59 45l12 12m0-12L59 57"}/>
              <path d="M78 11v8m-4-4h8M7 51v5m-2.5-2.5h5" opacity=".6"/>
            </svg>
          </header>
          {progress[a.status]>0 && <ol className={s.steps} aria-label="办理进度">
            {["已提交", a.status === "PENDING" ? "核验中" : "核验完成", progress[a.status] === 3 ? "已同意" : "办理结果"].map((label,index)=><li key={label} aria-current={index===progress[a.status]?"step":undefined} data-done={index<progress[a.status]}>
              <span aria-hidden="true">{index<progress[a.status]?"✓":""}</span>{label}
            </li>)}
          </ol>}
          <dl className={s.facts}>
            {a.studentMessage && <><dt>办理说明</dt><dd>{a.studentMessage}</dd></>}
            {a.periods.length > 0 && <><dt>申请核减</dt><dd>第 {a.periods.join("、")} 节</dd></>}
            {!!a.approvedPeriods?.length && progress[a.status]===3 && <>
              <dt>核准节次</dt><dd>第 {a.approvedPeriods.join("、")} 节，共 {a.approvedPeriods.length} 学时
                {remaining.length>0 && "，保留第 "+remaining.join("、")+" 节"}</dd>
            </>}
            <dt>申请说明</dt><dd>{a.description}</dd>
          </dl>
          {a.expiredProof && <p>证明材料已到期清理</p>}
          {a.attachments.length>0 && <div className={s.images}>
            {a.attachments.map(x=><SubmittedImage key={x.id} id={x.id}/>)}
          </div>}
          <footer className={s.actions}>
            <div className={s.number}>
              <small>申请编号</small>
              <code>{a.id}</code>
            </div>
          {a.status === "PENDING" && (
            <Button
              disabled={busy}
              onClick={() => {
                if (window.confirm("确定撤回这份申请吗？"))
                  mutation.mutate("withdraw");
              }}
            >
              撤回申请
            </Button>
          )}
          </footer>
        </section>
      )}
      {!a && !editable && <p>本条记录当前不受理申请。</p>}
      {editable && (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            if (busy) return;
            if (partial && !periods.length)
              return setError("请选择需要核减的节次");
            if (!description.trim()) return setError("请填写申请说明");
            setError("");
            mutation.mutate("submit");
          }}
        >
          <h2>{a ? "重新申请" : "申请销记录"}</h2>
          <fieldset disabled={busy}>
            {partial ? (
              <>
                <legend>申请核减节次</legend>
                <div className={s.periods}>
                  {r.periods.map((n) => (
                    <label key={n}>
                      <input
                        type="checkbox"
                        checked={periods.includes(n)}
                        onChange={(e) => {
                          setError("");
                          setPeriods(
                            e.target.checked
                              ? [...periods, n].sort((a, b) => a - b)
                              : periods.filter((p) => p !== n),
                          );
                        }}
                      />
                      第 {n} 节
                    </label>
                  ))}
                </div>
              </>
            ) : (
              <p>本次按整次申请核减</p>
            )}
            <label htmlFor="description">申请说明</label>
            <textarea
              id="description"
              rows={2}
              placeholder="请说明当天的情况"
              value={description}
              onChange={(e) => {
                setDescription(e.target.value);
                setError("");
              }}
            />
            <label htmlFor="proof">证明图片 <small>选填</small><span className={s.counter}>{files.length + kept.length}/3</span></label>
            {a&&kept.length>0&&<p>沿用上次证明 {kept.length} 张 <Button type="button" onClick={()=>setKept([])}>不再沿用</Button></p>}
            <div className={s.images}>
              {files.map((file, i) => (
                <div key={i}>
                  <Picture blob={file} />
                  <Button
                    type="button"
                    aria-label={"移除图片" + (i + 1)}
                    onClick={() => {
                      setFiles(files.filter((_, j) => j !== i));
                      setError("");
                    }}
                  >
                    移除
                  </Button>
                </div>
              ))}
              {files.length+kept.length < 3 && (
                <label className={s.picker}>
                  <Icon name="addImage" />选择图片
                  <input
                    id="proof"
                    type="file"
                    accept="image/jpeg,image/png,image/webp"
                    multiple
                    onChange={(e) => {
                      const next = [
                        ...files,
                        ...Array.from(e.target.files ?? []),
                      ];
                      e.target.value = "";
                      const issue = next.length+kept.length>3?"最多选择 3 张图片":checkImages(next);
                      setError(issue);
                      if (!issue) setFiles(next);
                    }}
                  />
                </label>
              )}
            </div>
            {error && <p role="alert">{error}</p>}
            <Button type="submit" className="primary" disabled={busy}>
              {busy ? "提交中…" : "提交申请"}
            </Button>
          </fieldset>
        </form>
      )}
      {mutation.isError && <p role="alert">{message(mutation.error)}</p>}
    </div>
  );
}
