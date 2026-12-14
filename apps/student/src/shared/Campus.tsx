import partners from "../assets/partners.webp";
import logo from "../assets/college.webp";

export function Campus() {
  return (
    <header className="campus">
      <img
        className="brand"
        src={logo}
        width="900"
        height="300"
        alt="湖南科技大学计算机科学与工程学院 · 学生日常管理系统"
      />
      <svg
        className="plane"
        viewBox="0 0 190 100"
        fill="none"
        stroke="#215bc6"
        strokeWidth="1.6"
        aria-hidden="true"
      >
        <path
          strokeDasharray="4 4"
          strokeLinecap="round"
          d="M1 98C58 89 109 42 77 39S70 109 146 34"
        />
        <path
          fill="#fff"
          strokeLinejoin="round"
          d="M132 14 186 3 154 37 150 26Z"
        />
        <path
          fill="#a5d2ff"
          strokeLinejoin="round"
          d="m145 23 41-20-36 23-4 11Z"
        />
      </svg>
      <div className="partners">
        <img
          src={partners}
          width="1152"
          height="1053"
          fetchPriority="high"
          alt=""
        />
      </div>
    </header>
  );
}
