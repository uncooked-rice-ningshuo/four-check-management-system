import {Alert,Button,Table,Typography} from 'antd'
import {useQuery} from '@tanstack/react-query'
import {ReportRemovals} from '../../features/reporting/ui/ReportRemovals'
import {removalWeeks} from '../../shared/api/removalApi'

// An action-only grant must never fetch full report snapshots or statistics.
export function RemovalWorkbench({publish,handle}:{publish:boolean;handle:boolean}){
 const weeks=useQuery({queryKey:['reports','removal-weeks'],queryFn:removalWeeks,retry:false,gcTime:0})
 return <section><Typography.Title level={2}>通报工作台</Typography.Title>
 {weeks.isError?<Alert type="error" title="周通报加载失败" action={<Button onClick={()=>void weeks.refetch()}>刷新</Button>}/>:
 <Table rowKey="id" loading={weeks.isLoading} dataSource={weeks.data} columns={[
 {title:'学期',dataIndex:'semesterName'},{title:'周次',render:(_,week)=>'第'+week.weekNo+'周'},
 {title:'当前草稿',render:(_,week)=>'V'+week.versionNo},
 {title:'操作',render:(_,week)=><ReportRemovals key={week.id+'-'+week.rowVersion} report={week} version={{id:week.versionId,versionNo:week.versionNo}} publish={publish} handle={handle} correct={false}/>}
 ]}/>}
 </section>
}
