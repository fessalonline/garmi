export class CreateUserDto {
  readonly name: string;
  readonly email: string;
  readonly role?: 'admin' | 'member';
  readonly tags: string[];
}
