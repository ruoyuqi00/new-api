/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import './yucore-background.css'

type YucoreBackgroundProps = {
  tone?: 'hero' | 'auth' | 'reading' | 'console'
}

export function YucoreBackground({ tone = 'reading' }: YucoreBackgroundProps) {
  const foregroundScene = tone === 'hero' || tone === 'auth'

  return (
    <picture className='yucore-landscape' data-tone={tone} aria-hidden='true'>
      <source
        media='(max-width: 640px) and (orientation: portrait)'
        srcSet='/yucore/jade-horizon-mist-portrait.webp'
      />
      <img
        src='/yucore/jade-horizon-mist.webp'
        alt=''
        decoding='async'
        fetchPriority={foregroundScene ? 'high' : 'auto'}
      />
    </picture>
  )
}
