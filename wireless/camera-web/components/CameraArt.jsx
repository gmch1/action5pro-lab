// Original, self-contained illustration. The front LCD is a drawing, not a live feed.
export default function CameraArt() {
  return (
    <svg viewBox="0 0 390 260" className="camera-art" aria-hidden="true">
      <defs>
        <linearGradient id="body" x2=".2" y2="1">
          <stop stopColor="#595c5e" />
          <stop offset=".13" stopColor="#333638" />
          <stop offset=".8" stopColor="#1c1e21" />
          <stop offset="1" stopColor="#0c0d10" />
        </linearGradient>
        <linearGradient id="rim" x2=".8" y2="1">
          <stop stopColor="#a4a9ac" />
          <stop offset=".32" stopColor="#373a40" />
          <stop offset=".7" stopColor="#101114" />
          <stop offset="1" stopColor="#70767b" />
        </linearGradient>
        <radialGradient id="glass" cx=".4" cy=".4">
          <stop stopColor="#322b46" />
          <stop offset=".26" stopColor="#061218" />
          <stop offset=".55" stopColor="#142d33" />
          <stop offset=".78" stopColor="#243046" />
          <stop offset="1" stopColor="#080b0e" />
        </radialGradient>
        <linearGradient id="sky" x2="0" y2="1">
          <stop stopColor="#74889c" />
          <stop offset=".6" stopColor="#f7c484" />
          <stop offset="1" stopColor="#543629" />
        </linearGradient>
        <radialGradient id="shadow">
          <stop stopOpacity=".9" />
          <stop offset="1" stopOpacity="0" />
        </radialGradient>
        <pattern id="grip" width="4" height="4" patternUnits="userSpaceOnUse">
          <circle cx="1" cy="1" r=".75" fill="#bbb" opacity=".3" />
        </pattern>
      </defs>
      <ellipse cx="200" cy="225" rx="184" ry="24" fill="url(#shadow)" />
      <g transform="rotate(-5 193 130)">
        <rect
          x="56"
          y="28"
          width="69"
          height="15"
          rx="6"
          fill="#212528"
          stroke="#696b6a"
        />
        <path d="M65 30h50" stroke="#db543d" strokeWidth="3" />
        <rect x="19" y="41" width="344" height="188" rx="33" fill="#0d0e10" />
        <rect
          x="18"
          y="37"
          width="344"
          height="186"
          rx="32"
          fill="url(#body)"
          stroke="url(#rim)"
          strokeWidth="2"
        />
        <rect
          x="22"
          y="41"
          width="335"
          height="177"
          rx="28"
          fill="url(#grip)"
        />
        <rect
          x="33"
          y="56"
          width="160"
          height="146"
          rx="16"
          fill="#0c0e11"
          stroke="#555"
        />
        <rect x="44" y="71" width="138" height="115" rx="9" fill="url(#sky)" />
        <circle cx="141" cy="111" r="14" fill="#ffefb8" />
        <path
          d="M44 142l28-28 17 17 25-26 30 30 17-11 21 13v43H44"
          fill="#84645d"
        />
        <path d="M44 158l40-27 10 8 29-13 17 8 42 11v35H44" fill="#4f494c" />
        <path d="M44 140l62 25 76-29v41q0 9-9 9H53q-9 0-9-9" fill="#1c242a" />
        <path
          d="M119 158q-23 7 3 12t-8 16H92q48-11 21-14t6-14"
          fill="#eabd78"
        />
        <path d="M43 72h94L68 186H44" fill="white" opacity=".07" />
        <rect
          x="199"
          y="45"
          width="155"
          height="160"
          rx="31"
          fill="#101215"
          stroke="#525454"
        />
        <circle
          cx="277"
          cy="120"
          r="78"
          fill="#08090b"
          stroke="url(#rim)"
          strokeWidth="4"
        />
        <circle
          cx="277"
          cy="120"
          r="71"
          fill="#16191e"
          stroke="#ac3d31"
          strokeWidth="2"
        />
        <circle cx="277" cy="120" r="63" fill="#06070b" stroke="#4b5056" />
        <circle cx="277" cy="120" r="52" fill="url(#glass)" stroke="#424851" />
        {[43, 36, 24, 15].map((r) => (
          <circle
            key={r}
            cx="277"
            cy="120"
            r={r}
            fill="#030708"
            fillOpacity=".45"
            stroke="#535d78"
            strokeOpacity=".42"
          />
        ))}
        <ellipse
          cx="257"
          cy="96"
          rx="15"
          ry="6"
          transform="rotate(-34 257 96)"
          fill="#cadeec"
          opacity=".42"
        />
        <circle cx="291" cy="141" r="6" fill="#725faf" opacity=".55" />
        <circle cx="195" cy="56" r="3" fill="#b1da88" />
        <text
          x="277"
          y="216"
          fontSize="12"
          letterSpacing="2"
          textAnchor="middle"
          fill="#e8e9ec"
          fontWeight="700"
        >
          ACTION 5 <tspan fill="#eb7460">PRO</tspan>
        </text>
      </g>
    </svg>
  );
}
