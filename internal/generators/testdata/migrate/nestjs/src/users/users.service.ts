import { Injectable, NotFoundException } from '@nestjs/common';
import { CreateUserDto } from './dto/create-user.dto';
import { User } from './entities/user.entity';

@Injectable()
export class UsersService {
  private readonly users: User[] = [];

  findAll(role?: string): User[] {
    return this.users.filter((u) => !role || u.role === role);
  }

  async findOne(id: number): Promise<User> {
    const user = this.users.find((u) => u.id === id);
    if (!user) throw new NotFoundException();
    return user;
  }

  create(dto: CreateUserDto): User {
    const user = { id: this.users.length + 1, ...dto, createdAt: new Date() };
    this.users.push(user);
    return user;
  }

  remove(id: string): void {}

  private audit(msg: string) {}
}
