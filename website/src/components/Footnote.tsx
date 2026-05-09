type Props = {
  demo: boolean;
};

export function Footnote({ demo }: Props) {
  return (
    <footer className="footnote">
      <span>Local snapshot from <code>data/snapshots.json</code>. Decisions are yours.</span>
      {demo && <span className="footnote__demo">Demo data</span>}
    </footer>
  );
}
