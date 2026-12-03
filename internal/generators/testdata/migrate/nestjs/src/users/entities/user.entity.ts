export interface User {
  id: number;
  name: string;
  email: string;
  role?: string;
  active: boolean;
  createdAt: Date;
  profile?: Record<string, unknown>;
}
