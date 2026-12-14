/** Stable template keys exposed in the insert picker. */
export const disciplineInsertFields: Record<string,string> = {
  'common.generatedDate':'生成日期','discipline.issueNumber':'发文字号',
  'discipline.studentName':'学生姓名','discipline.studentNumber':'学号','discipline.sex':'性别',
  'discipline.class':'责任班级','discipline.classNumber':'班级编号','discipline.enrollmentYear':'入学年级',
  'discipline.major':'专业名称','discipline.schoolYear':'学年','discipline.semester':'学期',
  'discipline.group':'累计项名称','discipline.amount':'累计值','discipline.unit':'累计单位',
  'discipline.violationCount':'来源记录数',
  'discipline.tier':'处分档位','discipline.authorityNumber':'文书依据','discipline.clauseReference':'依据条款',
  'discipline.decidedAt':'审批操作日期',
  'discipline.decisionDate':'文书确认日期（中文）','discipline.issuedDate':'印发日期',
}

/** Full key-to-label map including legacy aliases so historical templates keep rendering. */
export const disciplineFields: Record<string,string> = {
  ...disciplineInsertFields,
  'discipline.violationName':'累计项名称',
}
