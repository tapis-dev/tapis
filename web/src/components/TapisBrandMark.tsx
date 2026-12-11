interface TapisBrandMarkProps {
  size?: number;
  className?: string;
}

/**
 * Geometric Acid-Swiss Tapis brand mark: a precision sieve funnel forming the letter "T".
 * Drawn on a clean 24x24 integer grid using two solid primitives for razor-sharp rendering
 * from 16px favicons up to hero emblems.
 */
export function TapisBrandMark({ size = 24, className }: TapisBrandMarkProps) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      aria-hidden="true"
      className={className}
    >
      <path d="M4 5H20L15.75 10.5H8.25L4 5Z" fill="currentColor" />
      <path d="M9.75 12.5H14.25V19.5L9.75 17.5V12.5Z" fill="currentColor" />
    </svg>
  );
}
