import { Picker } from '../../shared/Picker'
import { useQuery } from '@tanstack/react-query'
import { options, type Params } from './optionsApi'
export function Snippets({
  scope,
  enabled,
  onChoose,
}: {
  scope: Params
  enabled: boolean
  onChoose: (text: string) => void
}) {
  const q = useQuery({
    queryKey: ['snippets', scope],
    queryFn: () => options(false, { ...scope, kind: 'situation-snippets' }),
    enabled,
  })
  if (!enabled) return null
  if (q.isError)
    return (
      <p>
        常用短语暂不可用，仍可手动填写。{' '}
        <button type="button" onClick={() => void q.refetch()}>
          重试
        </button>
      </p>
    )
  if (!q.data?.length) return null
  return (
    <Picker
      label="常用短语（选填）"
      placeholder="选择后可继续编辑"
      value=""
      items={q.data}
      change={(item) => {
        if (item) onChoose(item.label)
      }}
    />
  )
}
