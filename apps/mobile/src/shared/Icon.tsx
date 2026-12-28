const paths = {
  pin: 'M20 10c0 5-8 12-8 12S4 15 4 10a8 8 0 1 1 16 0ZM15 10a3 3 0 1 1-6 0 3 3 0 1 1 6 0',
  calendar: 'M4 5h16v16H4z M8 3v4m8-4v4M4 10h16M9 15l2 2 4-4',
  close: 'M6 6l12 12M6 18 18 6',
  filter:
    'M3 7h4m5 0h9M3 17h10m5 0h3M12 7a2.5 2.5 0 1 1-5 0 2.5 2.5 0 1 1 5 0M18 17a2.5 2.5 0 1 1-5 0 2.5 2.5 0 1 1 5 0',

  home: 'M3 10 12 3l9 7v10H3z M9 20v-6h6v6',
  work: 'M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z',

  next: 'm9 5 7 7-7 7',
  exit: 'M10 4H4v16h6 M10 12h11m-5-5 5 5-5 5',
  records:
    'M6 3h12a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2ZM8 8h8M8 12h8M8 16h4',
  send: 'M3 10 21 3l-7 18-3-8-8-3Zm8 3L21 3',
  edit: 'M13 4H4v16h16v-9M9 15l1-4 9-9 3 3-9 9-4 1ZM16 5l3 3',
  history: 'M3 12a9 9 0 1 0 2-6l-2 3m0-5v5h5m4-2v6l4 2',
  check: 'M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0ZM7 12l3 3 7-7',
  person: 'M20 21v-1a6 6 0 0 0-6-6h-4a6 6 0 0 0-6 6v1 M16 7a4 4 0 1 1-8 0 4 4 0 0 1 8 0',
  lock: 'M7 10V7a5 5 0 0 1 10 0v3 M6 10h12a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2v-7a2 2 0 0 1 2-2 M12 14v3',
  eye: 'M2 12Q12 -3 22 12Q12 27 2 12Z M15 12a3 3 0 1 1-6 0 3 3 0 0 1 6 0',
  hidden: 'M3 3l18 18 M9 5Q16 3 22 12l-3 4 M5 8l-3 4q6 9 14 6 M10 10a3 3 0 0 0 4 4',
  arrow: 'M4 12h16m-7-7 7 7-7 7',
  help: 'M22 12a10 10 0 1 1-20 0 10 10 0 0 1 20 0 M9 9a3 3 0 1 1 4 2.8q-1 .4-1 2.2 M12 17v.1',
}
export function Icon({ name }: { name: keyof typeof paths }) {
  return (
    <svg
      aria-hidden="true"
      width="22"
      height="22"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.8"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <path d={paths[name]} />
    </svg>
  )
}

// A common 40-unit grid keeps solid shapes legible at workbench and filter sizes.
const checklist = (
  <>
    <rect x="5" y="5" width="30" height="33" rx="6" fill="#3273f5" />
    <rect x="13" y="2" width="14" height="8" rx="3" fill="#91d4ff" />
    <path d="m12 22 5 5 11-12" stroke="white" strokeWidth="3.6" fill="none" />
  </>
)
const typeMarks = new Map([
  [
    'ATTENDANCE_RATE',
    <>
      <rect x="3" y="6" width="33" height="30" rx="6" fill="#3978f6" />
      <path d="M3 15h33v-3a6 6 0 0 0-6-6H9a6 6 0 0 0-6 6Z" fill="#83caff" />
      <path d="M12 4v5m15-5v5" stroke="#2457cf" strokeWidth="4" />
      <path d="M11 22h9m-9 6h4" stroke="white" strokeWidth="3" />
      <circle cx="30" cy="29" r="9" fill="#204fcc" />
      <path d="M27 26l6 6m0-6-6 6" stroke="white" strokeWidth="2.6" />
    </>,
  ],
  [
    'UNATTENDED_CLASSROOM',
    <>
      <rect x="8" y="2" width="24" height="36" rx="6" fill="#11b2ac" />
      <path d="M16 6h8m-6 27h4" stroke="white" strokeWidth="2.5" />
      <path d="M5 7l30 26" stroke="white" strokeWidth="7" />
      <path d="M5 7l30 26" stroke="#087b88" strokeWidth="4" />
    </>,
  ],
  [
    'MORNING_ATTENDANCE',
    <>
      <path d="M20 4v4M6 10l3 3m25-3-3 3" fill="none" stroke="#ffac28" strokeWidth="3.6" />
      <path d="M8 24a12 12 0 0 1 24 0Z" fill="#ffc64a" />
      <path d="M4 24h32M11 31h18" stroke="#fa8423" strokeWidth="4" />
    </>,
  ],
  [
    'EVENING_SELF_STUDY',
    <>
      <path d="M3 10q10-2 17 3 7-5 17-3v23q-9-2-17 3-8-5-17-3Z" fill="#4854d9" />
      <path d="M20 32V10Q14 5 6 5v23q8 0 14 4Z" fill="#94afff" />
      <path d="M20 32V10q6-5 14-5v23q-8 0-14 4Z" fill="#697cfa" />
      <path d="M20 11v20" stroke="white" strokeWidth="2" />
    </>,
  ],
  [
    'LATE_RETURN',
    <>
      <path d="M25 4A17 17 0 1 0 36 25 16 16 0 0 1 25 4Z" fill="#7359e9" />
      <circle cx="26" cy="25" r="12" fill="#a18afa" />
      <path d="M26 18v7l5 3" stroke="white" strokeWidth="3" fill="none" />
    </>,
  ],
  [
    'CLASSROOM_HYGIENE',
    <>
      <path d="M20 24v11m-8 0h16" stroke="#087d68" strokeWidth="3.8" />
      <rect x="2" y="5" width="36" height="24" rx="5" fill="#14b78d" />
      <path d="M9 13h16M9 19h9" stroke="white" strokeWidth="3" />
      <rect x="23" y="25" width="10" height="4" rx="1" fill="#83edc7" />
    </>,
  ],
  [
    'DORMITORY_HYGIENE',
    <>
      <rect x="6" y="11" width="11" height="8" rx="4" fill="#72d5ff" />
      <path d="M19 16a5 5 0 0 1 5-5h7a6 6 0 0 1 6 6v7H19Z" fill="#29b4ec" />
      <path d="M5 8v23m30-7v7" stroke="#1477d5" strokeWidth="4.5" />
      <rect x="3" y="20" width="34" height="7" rx="2" fill="#1477d5" />
    </>,
  ],
  [
    'PUBLIC_DORMITORY_HYGIENE',
    <>
      <path d="M22 14h10q4 0 4 4v18H22Z" fill="#78c3ff" />
      <path d="M4 36V10q0-3 3-4l15-4q4-1 4 3v31Z" fill="#3274ed" />
      <path d="M11 14h1m6 0h1m-8 7h1m6 0h1m12 0h1m-1 6h1" stroke="white" strokeWidth="3" />
      <path d="M12 36v-8h6v8" fill="#c7e7ff" />
    </>,
  ],
])

export function TypeIcon({ code = '' }: { code?: string }) {
  return (
    <svg
      className="check-art"
      aria-hidden="true"
      viewBox="0 0 40 40"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      {typeMarks.get(code) ?? checklist}
    </svg>
  )
}
