export interface Session {
    title: string;
}

export function readTitle(session: Session): string {
    return session.title;
}