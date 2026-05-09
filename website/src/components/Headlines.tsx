import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Separator } from "@/components/ui/separator";
import type { Snapshot } from "@/types";

type Props = {
  news: Snapshot["news"];
};

export function Headlines({ news }: Props) {
  if (!news || !news.length) {
    return (
      <Card>
        <CardHeader className="pb-2">
          <CardTitle className="text-sm font-medium text-muted-foreground">
            Headlines
          </CardTitle>
        </CardHeader>
        <CardContent>
          <p className="text-sm text-muted-foreground">No headlines.</p>
        </CardContent>
      </Card>
    );
  }

  const byTopic = new Map<string, Snapshot["news"]>();
  for (const h of news) {
    const topic = h.topic || "General";
    if (!byTopic.has(topic)) byTopic.set(topic, []);
    byTopic.get(topic)!.push(h);
  }
  const topics = Array.from(byTopic.entries());

  return (
    <Card>
      <CardHeader className="pb-2">
        <CardTitle className="text-sm font-medium text-muted-foreground">
          Headlines
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        {topics.map(([topic, items], i) => (
          <div key={topic} className="space-y-2">
            {i > 0 && <Separator className="my-2" />}
            <h3 className="text-xs uppercase tracking-wider text-muted-foreground">
              {topic}
            </h3>
            <ul className="space-y-1.5">
              {items.map((h, idx) => (
                <li key={`${h.link}-${idx}`} className="text-sm leading-snug">
                  <a
                    href={h.link || "#"}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="text-foreground hover:underline"
                  >
                    {h.title}
                  </a>
                  {h.source && (
                    <span className="ml-2 text-xs text-muted-foreground">
                      {h.source}
                    </span>
                  )}
                </li>
              ))}
            </ul>
          </div>
        ))}
      </CardContent>
    </Card>
  );
}
