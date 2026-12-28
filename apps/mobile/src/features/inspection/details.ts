export type DetailFields = {
  classId: string
  studentId: string
  dormitoryId: string
  classroomId: string
  courseId: string
  date: string
  result: string
  description: string
  remark: string
  start: string
  end: string
}
/** Construct only fields accepted by the selected inspection type. */
export function inspectionDetails(typeCode: string, v: DetailFields): Record<string, unknown> {
  const hygiene = ['DORMITORY_HYGIENE', 'CLASSROOM_HYGIENE', 'PUBLIC_DORMITORY_HYGIENE'].includes(typeCode)
  if (hygiene)
    return {
      ...(typeCode === 'CLASSROOM_HYGIENE'
        ? { classroomId: v.classroomId }
        : typeCode === 'DORMITORY_HYGIENE'
          ? { dormitoryId: v.dormitoryId }
          : { responsibleDormitoryIds: [v.dormitoryId] }),
      date: v.date,
      result: v.result,
      responsibleClassIds: [v.classId],
      responsibleStudentIds: [v.studentId],
      description: v.description,
      remark: v.remark,
    }
  const course = ['ATTENDANCE_RATE', 'UNATTENDED_CLASSROOM'].includes(typeCode)
  return {
    classId: v.classId,
    studentId: v.studentId,
    ...(typeCode === 'LATE_RETURN' ? { dormitoryId: v.dormitoryId } : {}),
    ...(course
      ? {
          courseId: v.courseId,
          classroomId: v.classroomId,
          period: `${v.start}-${v.end}`,
          ...(typeCode === 'ATTENDANCE_RATE' ? { absenceHours: Number(v.end) - Number(v.start) + 1 } : {}),
        }
      : typeCode === 'EVENING_SELF_STUDY'
        ? { classroomId: v.classroomId }
        : {}),
    date: v.date,
    remark: v.remark,
  }
}
