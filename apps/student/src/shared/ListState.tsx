import type { ReactNode } from "react";
import s from "./ListState.module.css";

export function ListState({
  error = false,
  children,
}: {
  error?: boolean;
  children: ReactNode;
}) {
  return (
    <div className={s.state} role={error ? "alert" : "status"}>
      <svg
        aria-hidden="true"
        width="152"
        height="112"
        viewBox="0 0 152 112"
        fill="none"
      >
        <ellipse cx="76" cy="98" rx="59" ry="6" fill="#dae5fa" />
        <circle cx="77" cy="53" r="48" fill="#e4eeff" />
        <path d="M25 82V37q0-6 6-6h25l9 9h54q7 0 7 7v40H25" fill="#779ee9" />
        <g transform="rotate(-9 76 50)">
          <rect
            x="48"
            y="15"
            width="61"
            height="70"
            rx="7"
            fill="white"
            stroke="#bed3ff"
            strokeWidth="2"
          />
          <path
            d="M60 30h25m-25 9h37m-37 9h29"
            stroke="#bad1fd"
            strokeWidth="5"
            strokeLinecap="round"
          />
        </g>
        <path
          d="M18 59q-1-5 5-5h103q6 0 5 6l-6 30q-1 5-7 5H32q-6 0-7-6Z"
          fill="#9bbefa"
        />
        <path
          d="M63 67h24"
          stroke="white"
          strokeWidth="5"
          strokeLinecap="round"
        />
        {error ? (
          <>
            <circle cx="115" cy="76" r="19" fill="#fa906a" />
            <path
              d="M115 66v11m0 8v.1"
              stroke="white"
              strokeWidth="5"
              strokeLinecap="round"
            />
          </>
        ) : (
          <>
            <circle
              cx="108"
              cy="68"
              r="15"
              fill="#eef7ff"
              stroke="#477add"
              strokeWidth="5"
            />
            <path
              d="m119 80 14 14"
              stroke="#477add"
              strokeWidth="7"
              strokeLinecap="round"
            />
          </>
        )}
      </svg>
      <div>{children}</div>
    </div>
  );
}
