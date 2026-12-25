# Drawing an invitation

How the pictures in `web/static/designs/` are made, so new ones look like they belong beside them. The file format (names, colour variables, text box, metadata) is described by any existing pair of `web/static/designs/{id}.svg` and `web/src/lib/designs/{id}.json`.

## What makes them work

- **One idea you can say in a sentence**, with a small story in it: the octopus holds the sign, the cat flies the rocket, the dog waits for a sausage. The story is what people remember.
- **One big shape.** The main subject fills 60 to 90% of the width and still reads at 160 px. Everything else is smaller than half its size.
- **The text has a place in the scene**: a tablecloth, a planet, a sign, the skirt of a gown, a snow bank. Draw that place first, at least 290 x 180 (of 500 x 700) and one flat colour, then build the picture around it.
- **One light, from the upper left.** Shade lies on the right and below, highlights on the left and above, on every single object.
- **Three to five depths.** Quiet background, middle, subject, then something cropped in front (leaves, coral, a tree).
- **One printing technique per design**, and only its own marks: cut paper has shadows and no outlines, linocut has gouge marks and no gradients.
- **Six colours.** One dark, one light, two or three for the subject, one bright accent used in small amounts. Skin, eyes, food and wood stay fixed: a green sausage is a bug.

## Colour

Shades are not extra palette colours. Lay black or white over a palette colour, and every colourway gets its shades for free:

```svg
<path d="..." fill="var(--d3,#9A6A9E)"/>
<path d="...the shaded part" fill="#0a1614" opacity=".17"/>   <!-- shade .12 to .25 -->
<path d="...the lit part" fill="#fff" opacity=".16"/>          <!-- light .10 to .35 -->
```

Change the mood between colourways, not just the hue: a night, a pastel, an earthy one, one on pale paper. Look at each one; gold on ivory needs a darker gold than gold on green.

## Techniques

Sizes are for the 500 x 700 space. `x-` stands for the design id.

**Form on a flat shape** (all characters). The shape minus itself, moved 6 to 14 px towards the light, leaves a crescent of shade on the far side. Do the same with white, moved half as far the other way.

```svg
<path id="x-p1" d="M10 10H90V90H10Z"/>  <clipPath id="x-c1"><use href="#x-p1"/></clipPath>
<use href="#x-p1" fill="var(--d4,#4FA79A)"/>
<g clip-path="url(#x-c1)">
  <path fill="#0a1614" fill-rule="evenodd" opacity=".16" d="M-4 -4H104V104H-4Z M1 3H81V83H1Z"/>
</g>
```

Keep the outer rectangle close to the shape: hidden parts still count when the browser works out the centre to sway around.

**Soft paper shadow without a filter** (cut paper). Three copies under the piece:

```svg
<use href="#x-p1" y="6.4" x="2.4" fill="#0a1614" stroke="#0a1614" stroke-width="9" opacity=".07"/>
<use href="#x-p1" y="4.8" x="1.8" fill="#0a1614" stroke="#0a1614" stroke-width="4" opacity=".1"/>
<use href="#x-p1" y="2.8" x="1" fill="#0a1614" opacity=".16"/>
```

**Print grain** (all). A 130 to 170 px tile with 100 to 190 specks, about 1.5 KB. One dark and one light tile of different sizes hide the repeat. Opacity .13 to .3; the linocut uses .55.

```svg
<pattern id="x-g1" width="130" height="130" patternUnits="userSpaceOnUse">
  <path d="M12 40h0M97 8h0M55 71h0..." stroke="#3a2010" stroke-width="1.5" stroke-linecap="round" opacity=".13"/>
</pattern>
```

`h0` with a round cap is a dot in 7 bytes. Use it for stars, snow, corn, stamens and stipple too.

**Stipple** (mid-century). Dots of 2 px, dense at the dark edge and thinning towards the light: distance from the edge = |normal distribution|, about a quarter of the radius. Two dots per pixel of radius is enough.

**Halftone** (screen print). A 6.5 px pattern with 3.5 px dots, rotated about 32 degrees, used as the fill of the shade crescent.

**Hand-cut edges** (screen print, linocut). Bake them into the path: walk along it in steps of 7 to 9 px and move each point with smooth noise by up to 2.5 px (print) or 4 px (lino), then save as whole numbers with relative `l` commands. Use the same noise field for the whole picture so neighbours move together. Scale it down for shapes under 160 px long or faces fall apart.

**Tapered limbs** (tentacles, necks, arms, trails). A curve through 4 to 6 points, with a width at both ends, outlined on both sides. For a curl, end the curve with 13 points on a spiral whose radius shrinks by 74% over 400 to 440 degrees. Suckers: spacing = 3 x radius, so they thin out with the arm.

**Watercolour** (peonies). Pigment is deep where a petal is tucked in, thin in the middle and pooled at the rim. A radial gradient at the petal's base does it: opacity .8, .3 at 55%, .24 at 86%, .5 at the rim, plus a 1.3 px outline in the same colour at 40%. Draw each ring of petals first in paper colour at 60 to 80%, then in pigment; without that the middle turns to mud. A peony is six rings: 8, 7, 7, 6, 5 and 3 petals at 1.06, .9, .72, .55, .38 and .24 of the size.

**Woodcut smoke** (barbecue). Overlapping circles: all in ink 4.5 px larger, then all in paper, then one carved spiral in each. Small near the food, large above.

**Gold** (deco). One `userSpaceOnUse` gradient across the whole page, light to dark to light, with 6 stops, shared by every line, so the metal catches one light.

**Ruffles** (gown). Tiers from the bottom up, each with a scalloped hem, narrow dark and light pleats that run from the waist to each scallop, a pale 5 px lace edge and a shadow on the tier below.

**Faces.** Eyes 7 to 8 px on a 100 px head, one white glint at the upper left, brows, a small off-centre smile, one warm cheek at 45 to 75%. Give everybody a job for their hands. If a pose or a face is hard, choose a view you can draw well: from behind, in profile, in a porthole.

## Motion

Classes: `float` (smoke, flowers, moon), `sway` (leaves, flags, tails), `twinkle` (stars, flames), `drift` (fish, snow). Five to fifteen marks per picture, on things that would really move. Put the class on a `<g>` inside the group that has the `transform`, never on the same element: CSS replaces the attribute. Things may shift by 8 px, so art at the page edge must run 20 px past it, and nothing may show a gap underneath.

## The wide picture

Do not shrink the portrait one. Put the subject on one side at 1.2 to 1.45 times its size, and turn the text's place into half of the page: the tablecloth becomes a panel, the planet grows, the snow bank becomes a hill. Text gets at least 410 x 370 of 1200 x 630.

## Staying under 60 KB

Whole numbers for anything larger than 20 px. Draw a flower or a petal once and repeat it with `<use>`. Put many small shapes of one colour into one path; twenty leaves as one path cost less than three `<use>` elements. Typical: 11 KB (deco) to 59 KB (cut paper).

## Common mistakes

- Judging it only at full size. Look at 500 and 160 px, every colourway, with a long title ("Bartholomew & Wilhelmina Featherstonehaugh-Okonkwo's party") in the box.
- Ages, dates or initials in the art. Three candles are fine, a carved 8 is not.
- Smoke that looks like feathers, corner fans that look like spider webs: ask what else a shape could be.
- Limbs that begin with a cut-off end beside the body. Start them well inside it.
- Two things of the same colour touching: the red coral vanished in front of the red arm.
- Accidental contact: a leaf tip on a hat, the moon on the arch, a berry on a letter. Overlap clearly or leave 10 px.
- Snow, stars or splashes inside the text box.
- Comparing colourways side by side in one page without giving each copy its own ids: gradients then all show the colours of the first copy.
- Filters and blend modes: beautiful, but redrawn for the whole picture on every frame of motion.

## Before you commit

In `web/`, with `npx playwright install chromium` done once:

1. Add four sentences a host might type to `tests/guest/design-search.spec.ts`.
2. `npm run designs` makes the link-preview pictures and the server's list of designs in `internal/designs/`. Commit them too: the server can't draw SVG.
3. `npm run check:designs` checks files, sizes, forbidden content, ids, the contrast of every colourway on the real drawing, awkward texts in the text box, and look-alikes.

A new font weight goes into both `src/lib/designs/fonts.ts` and `scripts/designs.mjs`.

Two optional fields in the description, for few designs: `"quiet": "<colourway>"` when it suits a memorial, in that colourway, and `"neutral": true` when it is festive without belonging to one holiday. Name a holiday among the words only if the drawing shows it.
