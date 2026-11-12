// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React from 'react'

// AndroidWrt logo (sources: docs/AndroidWrt.svg, docs/AndroidWrt-Icon.svg).
// Inline SVG + theme variables: the light theme keeps the original colors; in the dark theme the dark grey body turns light and the white details become cut-outs,
// otherwise the #273036 body would vanish on a dark background. Colors: see --logo-* in styles.css.

export function LogoIcon({ size = 28, title = 'AndroidWrt' }) {
  return (
    <svg className="logo-icon" viewBox="65 125 870 615" height={size} role="img" aria-label={title}>
      <g fill="none" stroke="var(--logo-green)" strokeWidth="35" strokeLinecap="round">
        <path d="M240 270 Q163 321 170 420" /><path d="M198 213 Q93 283 103 419" />
        <path d="M760 270 Q837 321 830 420" /><path d="M802 213 Q907 283 897 419" />
      </g>
      <path d="M385 246 L331 153 M615 246 L669 153" fill="none" stroke="var(--logo-green)" strokeWidth="37" strokeLinecap="round" />
      <path d="M229 461 C238 321 341 230 500 230 C659 230 762 321 771 461 L635 461 Q620 461 607 476 L571 511 L429 511 L393 476 Q380 461 365 461 Z" fill="var(--logo-green)" />
      <circle cx="383" cy="374" r="26" fill="var(--logo-paper)" />
      <circle cx="617" cy="374" r="26" fill="var(--logo-paper)" />
      <path d="M239 481 H366 Q379 481 388 490 L424 525 Q434 535 446 535 H554 Q566 535 576 525 L612 490 Q621 481 634 481 H762 C791 481 810 501 810 526 V645 Q810 679 777 679 H223 Q190 679 190 645 V526 C190 501 210 481 239 481 Z" fill="var(--logo-ink)" />
      <path d="M244 689 H320 V695 Q320 715 300 715 H264 Q244 715 244 695 Z M680 689 H756 V695 Q756 715 736 715 H700 Q680 715 680 695 Z" fill="var(--logo-ink)" />
      <path d="M500 543 V588 H341 M500 588 H659" fill="none" stroke="var(--logo-paper)" strokeWidth="20" strokeLinejoin="round" strokeLinecap="round" />
      <circle cx="500" cy="535" r="27" fill="var(--logo-paper)" /><circle cx="500" cy="535" r="11" fill="var(--logo-green)" />
      <circle cx="341" cy="588" r="27" fill="var(--logo-paper)" /><circle cx="341" cy="588" r="9" fill="var(--logo-green)" />
      <circle cx="659" cy="588" r="27" fill="var(--logo-paper)" /><circle cx="659" cy="588" r="9" fill="var(--logo-green)" />
      <g fill="var(--logo-green)"><circle cx="625" cy="641" r="17" /><circle cx="689" cy="641" r="17" /><circle cx="753" cy="641" r="17" /></g>
    </svg>
  )
}

// Wordmark "AndroidWrt": Android in brand green, Wrt in ink color (follows the theme)
const S = 'scale(0.06933594,-0.06933594)'
export function Wordmark({ size = 18 }) {
  return (
    <svg className="logo-word" viewBox="130 905 940 125" height={size} role="img" aria-label="AndroidWrt">
      <g fill="var(--logo-green)">
        <path transform={`translate(137.460,1020) ${S}`} d="M1094 272H492L397 0H10L563 1493H1022L1575 0H1188ZM588 549H997L793 1143Z" />
        <path transform={`translate(247.357,1020) ${S}`} d="M1298 682V0H938V111V522Q938 667 931.5 722.0Q925 777 909 803Q888 838 852.0 857.5Q816 877 770 877Q658 877 594.0 790.5Q530 704 530 551V0H172V1120H530V956Q611 1054 702.0 1100.5Q793 1147 903 1147Q1097 1147 1197.5 1028.0Q1298 909 1298 682Z" />
        <path transform={`translate(348.449,1020) ${S}`} d="M934 956V1556H1294V0H934V162Q860 63 771.0 17.0Q682 -29 565 -29Q358 -29 225.0 135.5Q92 300 92 559Q92 818 225.0 982.5Q358 1147 565 1147Q681 1147 770.5 1100.5Q860 1054 934 956ZM698 231Q813 231 873.5 315.0Q934 399 934 559Q934 719 873.5 803.0Q813 887 698 887Q584 887 523.5 803.0Q463 719 463 559Q463 399 523.5 315.0Q584 231 698 231Z" />
        <path transform={`translate(450.096,1020) ${S}`} d="M1004 815Q957 837 910.5 847.5Q864 858 817 858Q679 858 604.5 769.5Q530 681 530 516V0H172V1120H530V936Q599 1046 688.5 1096.5Q778 1147 903 1147Q921 1147 942.0 1145.5Q963 1144 1003 1139Z" />
        <path transform={`translate(520.125,1020) ${S}`} d="M705 891Q586 891 523.5 805.5Q461 720 461 559Q461 398 523.5 312.5Q586 227 705 227Q822 227 884.0 312.5Q946 398 946 559Q946 720 884.0 805.5Q822 891 705 891ZM705 1147Q994 1147 1156.5 991.0Q1319 835 1319 559Q1319 283 1156.5 127.0Q994 -29 705 -29Q415 -29 251.5 127.0Q88 283 88 559Q88 835 251.5 991.0Q415 1147 705 1147Z" />
        <path transform={`translate(617.681,1020) ${S}`} d="M172 1120H530V0H172ZM172 1556H530V1264H172Z" />
        <path transform={`translate(666.354,1020) ${S}`} d="M934 956V1556H1294V0H934V162Q860 63 771.0 17.0Q682 -29 565 -29Q358 -29 225.0 135.5Q92 300 92 559Q92 818 225.0 982.5Q358 1147 565 1147Q681 1147 770.5 1100.5Q860 1054 934 956ZM698 231Q813 231 873.5 315.0Q934 399 934 559Q934 719 873.5 803.0Q813 887 698 887Q584 887 523.5 803.0Q463 719 463 559Q463 399 523.5 315.0Q584 231 698 231Z" />
      </g>
      <g fill="var(--logo-ink)">
        <path transform={`translate(768.001,1020) ${S}`} d="M61 1493H430L688 408L944 1493H1315L1571 408L1829 1493H2195L1843 0H1399L1128 1135L860 0H416Z" />
        <path transform={`translate(924.631,1020) ${S}`} d="M1004 815Q957 837 910.5 847.5Q864 858 817 858Q679 858 604.5 769.5Q530 681 530 516V0H172V1120H530V936Q599 1046 688.5 1096.5Q778 1147 903 1147Q921 1147 942.0 1145.5Q963 1144 1003 1139Z" />
        <path transform={`translate(994.660,1020) ${S}`} d="M563 1438V1120H932V864H563V389Q563 311 594.0 283.5Q625 256 717 256H901V0H594Q382 0 293.5 88.5Q205 177 205 389V864H27V1120H205V1438Z" />
      </g>
    </svg>
  )
}
