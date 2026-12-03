export interface Widget {
    title: string;
}

export function label(widget: Widget): string {
    return widget.title;
}