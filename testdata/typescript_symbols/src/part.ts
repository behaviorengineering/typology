export interface LabelPart {
    order: number;
}

export class WiredPart implements LabelPart {
    readonly order = 1;
}