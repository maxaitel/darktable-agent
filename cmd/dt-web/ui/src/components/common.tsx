import type { ComponentProps, ReactNode } from 'react'
import { useSyncExternalStore } from 'react'
import { Volume2, VolumeX, LogOut, LogIn, Check, ArrowLeft, Camera } from 'lucide-react'
import { Button } from './ui/button'
import { Tooltip, TooltipContent, TooltipTrigger } from './ui/tooltip'
import {
  DropdownMenu,
  DropdownMenuTrigger,
  DropdownMenuGroup,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
} from './ui/dropdown-menu'
import { Avatar, AvatarFallback } from './ui/avatar'
import { Separator } from './ui/separator'
import type { Session } from '@/lib/api'
import { cue, enabled, setSound, subscribeSound } from '@/lib/sounds'

export function IconButton({
  label,
  children,
  ...rest
}: ComponentProps<typeof Button> & { label: string }) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Button variant="ghost" size="icon-lg" aria-label={label} {...rest}>
          {children}
        </Button>
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  )
}
export function Header({
  filename,
  session,
  account,
  children,
}: {
  filename?: string
  session: Session
  account: () => void
  children?: ReactNode
}) {
  const sound = useSyncExternalStore(subscribeSound, enabled)
  const initials = (session.email?.split('@')[0] ?? '').slice(0, 2).toUpperCase()
  return (
    <header className="bar" data-photo={!!filename}>
      <a
        className="brand"
        href="#library"
        aria-label="Darkroom home"
        onClick={() => filename && cue('whisk')}
      >
        <img src="/aperture.svg" alt="" />
        <span>darkroom</span>
      </a>
      {filename && (
        <>
          <Separator orientation="vertical" className="nav-gap" />
          <Button asChild variant="ghost" className="back">
            <a href="#library" onClick={() => cue('whisk')}>
              <ArrowLeft data-icon="inline-start" />
              Library
            </a>
          </Button>
          <span className="filename truncate" title={filename}>
            {filename}
          </span>
        </>
      )}
      <div className="bar-right">
        {children}
        <IconButton
          label={sound ? 'Mute sounds' : 'Turn sounds on'}
          aria-pressed={sound}
          className="sound"
          onClick={() => {
            setSound(!sound)
          }}
        >
          {sound ? <Volume2 /> : <VolumeX />}
        </IconButton>
        {!filename && <Separator orientation="vertical" />}
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="ghost" size="icon-lg" className="account" aria-label="Account">
              <Avatar>
                <AvatarFallback>{initials || <Camera />}</AvatarFallback>
              </Avatar>
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="profile-menu" sideOffset={10}>
            <DropdownMenuGroup>
              <DropdownMenuLabel>{session.email || 'Local editor'}</DropdownMenuLabel>
              <div className="profile-detail">
                {session.hosted
                  ? 'Personal library'
                  : session.account
                    ? 'Signed in with ChatGPT'
                    : 'Codex disconnected'}
              </div>
            </DropdownMenuGroup>
            <DropdownMenuSeparator />
            <DropdownMenuGroup>
              <DropdownMenuItem
                onSelect={() => {
                  setSound(!sound)
                }}
              >
                {sound ? <Volume2 /> : <VolumeX />}Sounds{sound && <Check className="ml-auto" />}
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={account}>
                {session.hosted || session.account ? (
                  <>
                    <LogOut />
                    {session.hosted ? 'Sign out of Cloudflare Access' : 'Sign out of Codex'}
                  </>
                ) : (
                  <>
                    <LogIn />
                    Sign in with ChatGPT
                  </>
                )}
              </DropdownMenuItem>
            </DropdownMenuGroup>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
    </header>
  )
}
