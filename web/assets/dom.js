const spanishText = new Map(Object.entries({
  'Início': 'Inicio', 'Para você': 'Para ti', 'Adicionadas recentemente': 'Añadidas recientemente',
  'Mais ouvidas': 'Más escuchadas', 'Artistas para você': 'Artistas para ti',
  'Álbuns': 'Álbumes', 'Álbum': 'Álbum', 'Playlists': 'Listas de reproducción', 'Playlist': 'Lista de reproducción', 'Biblioteca': 'Biblioteca',
  'Sua Biblioteca': 'Tu biblioteca', 'Músicas': 'Canciones', 'Música': 'Canción', 'Faixas': 'Pistas',
  'Buscar': 'Buscar', 'Entrar': 'Iniciar sesión', 'Criar conta': 'Crear cuenta',
  'Explorar músicas': 'Explorar canciones', 'Catálogo': 'Catálogo', 'Artistas': 'Artistas', 'Artista': 'Artista', 'Curtidas': 'Me gusta',
  'Histórico': 'Historial', 'Downloads': 'Descargas', 'Minha Conta': 'Mi cuenta', 'Conta': 'Cuenta',
  'Configurações': 'Configuración', 'Sair': 'Salir', 'Nova playlist': 'Nueva lista',
  'Criar playlist': 'Crear lista', 'Sua biblioteca está vazia.': 'Tu biblioteca está vacía.',
  'Nenhuma playlist ainda': 'Todavía no hay listas', 'Entre para criar playlists': 'Inicia sesión para crear listas',
  'Nenhuma playlist ainda.': 'Todavía no hay listas.', 'Nenhuma playlist criada.': 'Todavía no has creado listas.',
  'Nenhuma música na biblioteca.': 'No hay canciones en la biblioteca.', 'Nenhum artista disponível.': 'No hay artistas disponibles.',
  'Nenhum álbum disponível.': 'No hay álbumes disponibles.', 'Nenhuma categoria ainda.': 'Todavía no hay categorías.',
  'Categorias': 'Categorías', 'Categoria': 'Categoría', 'Tudo': 'Todo', 'Tipo de pesquisa': 'Tipo de búsqueda',
  'O que você quer ouvir?': '¿Qué quieres escuchar?', 'Nada encontrado.': 'No se encontraron resultados.',
  'Voltar': 'Volver', 'Voltar para artistas': 'Volver a artistas', 'Voltar para a biblioteca': 'Volver a la biblioteca',
  'Tocar': 'Reproducir', 'Pausar': 'Pausar', 'Baixar música': 'Descargar canción',
  'Adicionar à playlist': 'Añadir a la lista', 'Copiar link': 'Copiar enlace', 'Aleatório': 'Aleatorio',
  'Fila': 'Cola', 'Próximas músicas na reprodução': 'Próximas canciones en reproducción',
  'Instalar aplicativo': 'Instalar aplicación', 'Ativar notificações': 'Activar notificaciones',
  'Desativar notificações': 'Desactivar notificaciones', 'Notificações': 'Notificaciones',
  'Servidor': 'Servidor', 'Downloads iniciados nesta conta': 'Descargas iniciadas en esta cuenta',
  'Músicas que você tocou recentemente': 'Canciones que escuchaste recientemente',
  'Entre com sua conta para criar e acessar suas playlists.': 'Inicia sesión para crear y acceder a tus listas.',
  'Você já pode ouvir todas as músicas do catálogo sem criar conta.': 'Ya puedes escuchar todas las canciones del catálogo sin crear una cuenta.',
  'O administrador precisa adicionar músicas ao catálogo.': 'El administrador debe añadir canciones al catálogo.',
  'Minha conta': 'Mi cuenta',
  'Conectado como': 'Conectado como', 'Telefone: ': 'Teléfono: ', 'Seus gostos: ': 'Tus gustos: ',
  'Fechar': 'Cerrar', 'Tela cheia': 'Pantalla completa',
  'Anterior': 'Anterior', 'Próxima': 'Siguiente', 'Retroceder 5 segundos': 'Retroceder 5 segundos',
  'Avançar 5 segundos': 'Avanzar 5 segundos', 'Repetir': 'Repetir', 'Abrir menu': 'Abrir menú',
  'Desconhecido': 'Desconocido', 'Indisponível': 'No disponible',
  'Sua conta': 'Tu cuenta', 'Carregando…': 'Cargando…', 'Carregando notificações…': 'Cargando notificaciones…',
  'Nenhuma notificação por enquanto.': 'Todavía no hay notificaciones.',
  'Não foi possível carregar as notificações.': 'No se pudieron cargar las notificaciones.',
  'Boa madrugada': 'Buenas noches', 'Bom dia': 'Buenos días', 'Boa tarde': 'Buenas tardes', 'Boa noite': 'Buenas noches',
  'Cancelar': 'Cancelar', 'Salvar': 'Guardar', 'Adicionar à fila': 'Añadir a la cola', 'Remover da fila': 'Quitar de la cola',
}))

function inSpanish() {
  const code = String(window.location.pathname || '').split('/').filter(Boolean)[0]?.toLowerCase()
  return ['mx', 'co', 'ar', 'cl', 'pe'].includes(code)
}

function localized(value) {
  const text = String(value)
  return inSpanish() ? (spanishText.get(text) ?? text) : text
}

export function el(tag, attrs = {}, ...children) {
  const node = document.createElement(tag)
  for (const [k, v] of Object.entries(attrs)) {
    if (v === undefined || v === null || v === false) continue
    if (k === 'class') node.className = v
    else if (k === 'html') node.innerHTML = v
    else if (k === 'style') node.setAttribute('style', v)
    else if (k.startsWith('on')) node.addEventListener(k.slice(2), v)
    else node.setAttribute(k, v === true ? '' : ['aria-label', 'aria-description', 'title', 'placeholder'].includes(k) ? localized(v) : String(v))
  }
  for (const c of children.flat()) {
    if (c == null) continue
    node.append(c instanceof Node ? c : document.createTextNode(localized(c)))
  }
  return node
}
