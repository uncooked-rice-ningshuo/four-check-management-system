import { expect, it } from 'vitest'
import { inspectionDetails, type DetailFields } from './details'
const fields: DetailFields = {
  classId: 'class',
  studentId: 'student',
  dormitoryId: 'dorm',
  classroomId: 'room',
  courseId: 'course',
  date: '2026-12-01',
  result: 'UNQUALIFIED',
  description: '情况',
  remark: '备注',
  start: '3',
  end: '4',
}
it('creates the accepted fields for the five attendance and conduct checks', () => {
  expect(inspectionDetails('ATTENDANCE_RATE', fields)).toMatchObject({
    period: '3-4',
    absenceHours: 2,
    courseId: 'course',
  })
  expect(inspectionDetails('UNATTENDED_CLASSROOM', fields)).not.toHaveProperty('absenceHours')
  expect(inspectionDetails('MORNING_ATTENDANCE', fields)).toEqual({
    classId: 'class',
    studentId: 'student',
    date: '2026-12-01',
    remark: '备注',
  })
  expect(inspectionDetails('LATE_RETURN', fields)).toMatchObject({ dormitoryId: 'dorm' })
  expect(inspectionDetails('LATE_RETURN', fields)).not.toHaveProperty('time')
  expect(inspectionDetails('EVENING_SELF_STUDY', fields)).not.toHaveProperty('period')
  expect(inspectionDetails('EVENING_SELF_STUDY', fields)).not.toHaveProperty('absenceHours')
})
it('sends one responsible student and the correct object for each hygiene check', () => {
  const dorm = inspectionDetails('DORMITORY_HYGIENE', fields),
    classroom = inspectionDetails('CLASSROOM_HYGIENE', fields),
    common = inspectionDetails('PUBLIC_DORMITORY_HYGIENE', fields)
  for (const value of [dorm, classroom, common])
    expect(value).toMatchObject({
      responsibleClassIds: ['class'],
      responsibleStudentIds: ['student'],
      description: '情况',
    })
  expect(dorm).toHaveProperty('dormitoryId', 'dorm')
  expect(classroom).toHaveProperty('classroomId', 'room')
  expect(common).toHaveProperty('responsibleDormitoryIds', ['dorm'])
  expect(common).not.toHaveProperty('areaId')
})
